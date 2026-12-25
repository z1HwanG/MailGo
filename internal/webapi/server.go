// Package webapi serves the browser Webmail and admin console, plus JSON endpoints for them.
package webapi

import (
	"bufio"
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"io"
	"io/fs"
	"log"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	gomessage "github.com/emersion/go-message"
	"github.com/emersion/go-message/mail"
	"github.com/emersion/go-message/textproto"
	"github.com/z1HwanG/MailGo/internal/backup"
	"github.com/z1HwanG/MailGo/internal/config"
	"github.com/z1HwanG/MailGo/internal/maildir"
	"github.com/z1HwanG/MailGo/internal/smtpsrv"
	"github.com/z1HwanG/MailGo/internal/store"
)

//go:embed static/*
var staticFS embed.FS

// Server holds dependencies for the web UI and user-facing API.
type Server struct {
	cfg     config.Config
	db      *store.DB
	mail    *maildir.Store
	backups *backup.Service
	inject  *smtpsrv.Injector
	sess    *SessionStore
}

// New builds the web server.
func New(cfg config.Config, db *store.DB, mail *maildir.Store, backups *backup.Service, inject *smtpsrv.Injector) *Server {
	return &Server{cfg: cfg, db: db, mail: mail, backups: backups, inject: inject, sess: newSessions()}
}

// Handler wires all HTTP routes.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("ok")) })
	mux.HandleFunc("POST /api/login", s.login)
	mux.HandleFunc("POST /api/logout", s.logout)
	mux.HandleFunc("GET /api/me", s.me)
	mux.HandleFunc("GET /api/messages", s.listMessages)
	mux.HandleFunc("GET /api/messages/{id}", s.getMessage)
	mux.HandleFunc("GET /api/messages/{id}/attachments/{index}", s.downloadAttachment)
	mux.HandleFunc("DELETE /api/messages/{id}", s.deleteMessage)
	mux.HandleFunc("POST /api/send", s.send)
	mux.HandleFunc("GET /api/admin/users", s.admin(s.adminUsers))
	mux.HandleFunc("POST /api/admin/users", s.admin(s.adminCreateUser))
	mux.HandleFunc("POST /api/admin/domains", s.admin(s.adminCreateDomain))
	mux.HandleFunc("GET /api/admin/backups", s.admin(s.adminListBackups))
	mux.HandleFunc("POST /api/admin/backups", s.admin(s.adminCreateBackup))
	mux.HandleFunc("POST /api/admin/backups/{name}/restore", s.admin(s.adminRestore))
	mux.HandleFunc("GET /api/admin/backups/{name}/download", s.admin(s.adminDownloadBackup))
	sub, _ := fs.Sub(staticFS, "static")
	mux.Handle("/", http.FileServer(http.FS(sub)))
	return mux
}

const maxWebAttachmentBytes = 16 << 20

type outAttachment struct {
	Filename    string
	ContentType string
	Data        []byte
}

type attachmentInfo struct {
	Index       int    `json:"index"`
	Filename    string `json:"filename"`
	ContentType string `json:"content_type"`
}

type parsedMessage struct {
	Subject     string
	From        string
	Body        string
	HTML        string
	Auth        string
	Attachments []attachmentInfo
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Server) cookieSession(r *http.Request) (sessionEntry, string, bool) {
	c, err := r.Cookie("session")
	if err != nil {
		return sessionEntry{}, "", false
	}
	e, ok := s.sess.get(c.Value)
	return e, c.Value, ok
}

func (s *Server) requireAuth(w http.ResponseWriter, r *http.Request) (sessionEntry, bool) {
	e, _, ok := s.cookieSession(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "请先登录"})
		return sessionEntry{}, false
	}
	return e, true
}

func (s *Server) admin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		e, ok := s.requireAuth(w, r)
		if !ok {
			return
		}
		if !e.isAdmin {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "需要管理员权限"})
			return
		}
		next(w, r)
	}
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if json.NewDecoder(r.Body).Decode(&body) != nil || body.Email == "" || body.Password == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "邮箱和密码不能为空"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	email := strings.ToLower(strings.TrimSpace(body.Email))
	isAdmin, err := s.db.CheckUserCredentials(ctx, email, body.Password)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "邮箱或密码错误"})
		return
	}
	token := s.sess.create(email, isAdmin)
	http.SetCookie(w, &http.Cookie{
		Name: "session", Value: token, Path: "/", HttpOnly: true,
		SameSite: http.SameSiteLaxMode, MaxAge: 7 * 24 * 3600,
	})
	_, _ = s.db.EnsureMailbox(ctx, email, "INBOX")
	writeJSON(w, http.StatusOK, map[string]any{"email": email, "is_admin": isAdmin})
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if _, tok, ok := s.cookieSession(r); ok {
		s.sess.drop(tok)
	}
	http.SetCookie(w, &http.Cookie{Name: "session", Value: "", Path: "/", MaxAge: -1})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	e, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"email": e.email, "is_admin": e.isAdmin})
}

func (s *Server) syncMaildir(ctx context.Context, email string) {
	rows, err := s.db.ListAllUserMessages(ctx, email)
	if err != nil {
		return
	}
	known := map[string]bool{}
	for _, r := range rows {
		known[r.RelPath] = true
	}
	root := s.mail.UserDir(email)
	_ = filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		if known[relSlash] || strings.Contains(relSlash, "/tmp/") || strings.HasSuffix(relSlash, "tmp") {
			return nil
		}
		parts := strings.Split(relSlash, "/")
		folder := "INBOX"
		if len(parts) >= 3 {
			folder = strings.TrimPrefix(parts[len(parts)-3], ".")
		}
		_, _ = s.db.InsertMessageAt(ctx, email, folder, relSlash, []string{}, info.Size())
		return nil
	})
}

func (s *Server) listMessages(w http.ResponseWriter, r *http.Request) {
	e, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	folder := r.URL.Query().Get("folder")
	if folder == "" {
		folder = "INBOX"
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	s.syncMaildir(ctx, e.email)
	msgs, err := s.db.ListFolderMessages(ctx, e.email, folder)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	type item struct {
		ID      uint32   `json:"id"`
		Subject string   `json:"subject"`
		From    string   `json:"from"`
		Flags   []string `json:"flags"`
		Size    int64    `json:"size"`
		Date    string   `json:"date"`
	}
	out := []item{}
	for _, m := range msgs {
		subj, from := previewHeaders(s.mail, e.email, m.RelPath)
		out = append(out, item{ID: uint32(m.ID), Subject: subj, From: from, Flags: m.Flags, Size: m.SizeBytes, Date: m.InternalDate.Format(time.RFC3339)})
	}
	folders, _ := s.db.DistinctFolders(ctx, e.email)
	writeJSON(w, http.StatusOK, map[string]any{"messages": out, "folders": folders})
}

func previewHeaders(m *maildir.Store, email, rel string) (string, string) {
	rc, err := m.Open(email, rel)
	if err != nil {
		return "(读取失败)", ""
	}
	defer rc.Close()
	tpHdr, err := textproto.ReadHeader(bufio.NewReader(io.LimitReader(rc, 32<<10)))
	if err != nil {
		return "(无主题)", ""
	}
	mh := mail.Header{Header: gomessage.Header{Header: tpHdr}}
	subj, _ := mh.Subject()
	if subj == "" {
		subj = "(无主题)"
	}
	return subj, tpHdr.Get("From")
}

func (s *Server) getMessage(w http.ResponseWriter, r *http.Request) {
	e, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	m, err := s.db.GetMessageByUID(ctx, e.email, id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "邮件不存在"})
		return
	}
	rc, err := s.mail.Open(e.email, m.RelPath)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "文件缺失"})
		return
	}
	defer rc.Close()
	view, err := parseMessageParts(rc)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	flags := m.Flags
	if !flagSeen(flags) {
		flags = append(append([]string{}, flags...), `\Seen`)
		_ = s.db.UpdateFlags(ctx, e.email, m.RelPath, m.Flags, flags)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id": m.ID, "subject": view.Subject, "from": view.From, "body": view.Body,
		"html": view.HTML,
		"auth": view.Auth, "attachments": view.Attachments, "flags": flags, "size": m.SizeBytes,
	})
}

func (s *Server) downloadAttachment(w http.ResponseWriter, r *http.Request) {
	e, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	index, _ := strconv.Atoi(r.PathValue("index"))
	if id <= 0 || index < 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "附件参数无效"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	m, err := s.db.GetMessageByUID(ctx, e.email, id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "邮件不存在"})
		return
	}
	rc, err := s.mail.Open(e.email, m.RelPath)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "文件缺失"})
		return
	}
	defer rc.Close()
	mr, err := mail.CreateReader(rc)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	current := 0
	for {
		p, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			break
		}
		filename, contentType, isAttachment := attachmentMeta(p)
		if isAttachment {
			if current == index {
				if filename == "" {
					filename = "attachment"
				}
				if contentType == "" {
					contentType = "application/octet-stream"
				}
				w.Header().Set("Content-Type", contentType)
				w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": filename}))
				w.Header().Set("X-Content-Type-Options", "nosniff")
				_, _ = io.Copy(w, p.Body)
				return
			}
			current++
		}
		_, _ = io.Copy(io.Discard, p.Body)
	}
	writeJSON(w, http.StatusNotFound, map[string]string{"error": "附件不存在"})
}

func parseMessageParts(r io.Reader) (parsedMessage, error) {
	mr, err := mail.CreateReader(r)
	if err != nil {
		return parsedMessage{}, err
	}
	view := parsedMessage{Attachments: []attachmentInfo{}}
	view.Subject, _ = mr.Header.Subject()
	if fromAddrs, _ := mr.Header.AddressList("From"); len(fromAddrs) > 0 {
		view.From = fromAddrs[0].String()
	}
	view.Auth = mr.Header.Get("Authentication-Results")
	attachmentIndex := 0
	for {
		p, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			if view.Body == "" && len(view.Attachments) == 0 {
				return view, err
			}
			break
		}
		if h, ok := p.Header.(*mail.InlineHeader); ok {
			ct, _, _ := h.ContentType()
			if (strings.HasPrefix(ct, "text/plain") || ct == "text") && view.Body == "" {
				b, _ := io.ReadAll(io.LimitReader(p.Body, 2<<20))
				view.Body = string(b)
				continue
			}
			if ct == "text/html" && view.HTML == "" {
				b, _ := io.ReadAll(io.LimitReader(p.Body, 2<<20))
				view.HTML = string(b)
				continue
			}
		}
		if filename, contentType, ok := attachmentMeta(p); ok {
			if filename == "" {
				filename = "attachment"
			}
			view.Attachments = append(view.Attachments, attachmentInfo{
				Index: attachmentIndex, Filename: filename, ContentType: contentType,
			})
			attachmentIndex++
		}
		_, _ = io.Copy(io.Discard, p.Body)
	}
	return view, nil
}

func attachmentMeta(p *mail.Part) (filename, contentType string, ok bool) {
	switch h := p.Header.(type) {
	case *mail.AttachmentHeader:
		filename, _ = h.Filename()
		contentType, _, _ = h.ContentType()
		return filename, contentType, true
	case *mail.InlineHeader:
		disposition, params, _ := h.ContentDisposition()
		filename = params["filename"]
		if filename == "" {
			_, contentTypeParams, _ := h.ContentType()
			filename = contentTypeParams["name"]
		}
		if disposition == "attachment" || filename != "" {
			contentType, _, _ = h.ContentType()
			return filename, contentType, true
		}
	}
	return "", "", false
}

func flagSeen(flags []string) bool {
	for _, f := range flags {
		if strings.EqualFold(f, `\Seen`) {
			return true
		}
	}
	return false
}

func (s *Server) deleteMessage(w http.ResponseWriter, r *http.Request) {
	e, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	rel, err := s.db.DeleteMessageByUID(ctx, e.email, id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "邮件不存在"})
		return
	}
	_ = s.mail.Remove(e.email, rel)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) send(w http.ResponseWriter, r *http.Request) {
	e, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	var to []string
	var subject, text string
	var attachments []outAttachment
	contentType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if strings.HasPrefix(strings.ToLower(contentType), "multipart/") {
		r.Body = http.MaxBytesReader(w, r.Body, 24<<20)
		if err := r.ParseMultipartForm(8 << 20); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "表单解析失败或附件过大"})
			return
		}
		if r.MultipartForm != nil {
			defer r.MultipartForm.RemoveAll()
		}
		to = splitRecipients(r.FormValue("to"))
		subject = strings.TrimSpace(r.FormValue("subject"))
		text = r.FormValue("text")
		var total int64
		for _, fh := range r.MultipartForm.File["attachments"] {
			if fh.Size > maxWebAttachmentBytes || total+fh.Size > maxWebAttachmentBytes {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "附件总大小不能超过 16MB"})
				return
			}
			f, err := fh.Open()
			if err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "读取附件失败: " + err.Error()})
				return
			}
			data, err := io.ReadAll(io.LimitReader(f, maxWebAttachmentBytes+1))
			_ = f.Close()
			if err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "读取附件失败: " + err.Error()})
				return
			}
			if int64(len(data)) > maxWebAttachmentBytes || total+int64(len(data)) > maxWebAttachmentBytes {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "附件总大小不能超过 16MB"})
				return
			}
			total += int64(len(data))
			filename := sanitizeAttachmentFilename(fh.Filename)
			attachments = append(attachments, outAttachment{
				Filename:    filename,
				ContentType: attachmentContentType(fh.Header.Get("Content-Type"), filename),
				Data:        data,
			})
		}
	} else {
		var body struct {
			To      []string `json:"to"`
			Subject string   `json:"subject"`
			Text    string   `json:"text"`
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式错误"})
			return
		}
		for _, value := range body.To {
			to = append(to, splitRecipients(value)...)
		}
		subject = strings.TrimSpace(body.Subject)
		text = body.Text
	}
	if len(to) == 0 || subject == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "收件人和主题不能为空"})
		return
	}
	raw, err := buildOutboundMessage(e.email, to, subject, text, attachments)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "组装邮件失败: " + err.Error()})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	if err := s.inject.SubmitFromWeb(ctx, e.email, to, raw); err != nil {
		log.Printf("web send failed: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "投递失败: " + err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func splitRecipients(raw string) []string {
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ';' || r == '\n' || r == '\r'
	})
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if value := strings.TrimSpace(part); value != "" {
			out = append(out, value)
		}
	}
	return out
}

func buildOutboundMessage(from string, to []string, subject, text string, attachments []outAttachment) ([]byte, error) {
	var raw bytes.Buffer
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	h := mail.Header{}
	h.SetAddressList("From", []*mail.Address{{Address: from}})
	toAddrs := make([]*mail.Address, 0, len(to))
	for _, t := range to {
		t = strings.TrimSpace(t)
		if t != "" {
			toAddrs = append(toAddrs, &mail.Address{Address: t})
		}
	}
	h.SetAddressList("To", toAddrs)
	h.SetSubject(subject)
	h.SetDate(time.Now())
	h.SetMessageID(strconv.FormatInt(time.Now().UnixNano(), 10) + "@mailgo")
	if len(attachments) > 0 {
		mw, err := mail.CreateWriter(&raw, h)
		if err != nil {
			return nil, err
		}
		textWriter, err := mw.CreateSingleInline(mail.InlineHeader{})
		if err != nil {
			return nil, err
		}
		if _, err := io.WriteString(textWriter, text); err != nil {
			return nil, err
		}
		if err := textWriter.Close(); err != nil {
			return nil, err
		}
		for _, attachment := range attachments {
			header := mail.AttachmentHeader{}
			header.SetContentType(attachment.ContentType, map[string]string{"name": attachment.Filename})
			header.SetFilename(attachment.Filename)
			part, err := mw.CreateAttachment(header)
			if err != nil {
				return nil, err
			}
			if _, err := part.Write(attachment.Data); err != nil {
				return nil, err
			}
			if err := part.Close(); err != nil {
				return nil, err
			}
		}
		if err := mw.Close(); err != nil {
			return nil, err
		}
		return raw.Bytes(), nil
	}
	h.Set("MIME-Version", "1.0")
	h.Set("Content-Type", "text/plain; charset=utf-8")
	h.Set("Content-Transfer-Encoding", "8bit")
	var hdrBuf bytes.Buffer
	if err := textproto.WriteHeader(&hdrBuf, h.Header.Header); err != nil {
		return nil, err
	}
	raw.Write(hdrBuf.Bytes())
	raw.WriteString("\r\n")
	raw.WriteString(strings.ReplaceAll(text, "\n", "\r\n"))
	return raw.Bytes(), nil
}

func sanitizeAttachmentFilename(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	if idx := strings.LastIndex(name, "/"); idx >= 0 {
		name = name[idx+1:]
	}
	name = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 || r == '"' || r == '/' || r == '\\' {
			return -1
		}
		return r
	}, name)
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == ".." {
		return "attachment"
	}
	runes := []rune(name)
	if len(runes) > 180 {
		name = string(runes[:180])
	}
	return name
}

func attachmentContentType(raw, filename string) string {
	if raw != "" {
		if mediaType, _, err := mime.ParseMediaType(raw); err == nil && mediaType != "" {
			return mediaType
		}
	}
	if inferred := mime.TypeByExtension(strings.ToLower(filepath.Ext(filename))); inferred != "" {
		if mediaType, _, err := mime.ParseMediaType(inferred); err == nil && mediaType != "" {
			return mediaType
		}
	}
	return "application/octet-stream"
}

func (s *Server) adminUsers(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.ListUsers(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

func (s *Server) adminCreateUser(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Email    string `json:"email"`
		Password string `json:"password"`
		IsAdmin  bool   `json:"is_admin"`
	}
	if json.NewDecoder(r.Body).Decode(&body) != nil || body.Email == "" || body.Password == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "邮箱和密码不能为空"})
		return
	}
	if err := s.db.AddUser(r.Context(), strings.ToLower(strings.TrimSpace(body.Email)), body.Password, body.IsAdmin); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) adminCreateDomain(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Domain string `json:"domain"`
	}
	if json.NewDecoder(r.Body).Decode(&body) != nil || body.Domain == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "域名不能为空"})
		return
	}
	_, err := s.db.Pool.Exec(r.Context(), `INSERT INTO domains (name) VALUES ($1) ON CONFLICT (name) DO NOTHING`, strings.ToLower(strings.TrimSpace(body.Domain)))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) adminListBackups(w http.ResponseWriter, r *http.Request) {
	items, err := s.backups.List()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if items == nil {
		items = []backup.Info{}
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) adminCreateBackup(w http.ResponseWriter, r *http.Request) {
	info, err := s.backups.Create(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "备份失败: " + err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, info)
}

func (s *Server) adminDownloadBackup(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	f, err := s.backups.Open(name)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "备份文件不存在"})
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", "application/zip")
	http.ServeContent(w, r, name, time.Time{}, f)
}

func (s *Server) adminRestore(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if _, err := s.backups.Verify(name); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "备份包校验未通过: " + err.Error()})
		return
	}
	rows, files, err := s.backups.CoreRows(name)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "读取备份失败: " + err.Error()})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute)
	defer cancel()
	if err := s.db.RestoreCoreRows(ctx, rows); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "恢复账号配置失败: " + err.Error()})
		return
	}
	for rel, data := range files {
		clean := filepath.Clean(filepath.FromSlash(rel))
		if filepath.IsAbs(clean) || strings.HasPrefix(clean, "..") {
			continue
		}
		dst := filepath.Join(s.cfg.MaildirRoot, clean)
		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			continue
		}
		if err := os.WriteFile(dst, data, 0o600); err != nil {
			log.Printf("restore write %s failed: %v", rel, err)
		}
	}
	entries, _ := os.ReadDir(s.cfg.MaildirRoot)
	restoredCount := 0
	for _, d := range entries {
		if !d.IsDir() || !strings.Contains(d.Name(), "@") {
			continue
		}
		s.syncMaildir(ctx, d.Name())
		restoredCount++
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "restored_users": restoredCount, "restored_files": len(files)})
}
