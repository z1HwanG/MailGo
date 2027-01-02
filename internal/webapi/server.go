// Package webapi serves the browser Webmail and admin console, plus JSON endpoints for them.
package webapi

import (
	"bufio"
	"context"
	"crypto/subtle"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"math"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"net/textproto"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/emersion/go-message/mail"
	"github.com/z1HwanG/MailGo/internal/backup"
	"github.com/z1HwanG/MailGo/internal/config"
	"github.com/z1HwanG/MailGo/internal/dkim"
	"github.com/z1HwanG/MailGo/internal/maildir"
	"github.com/z1HwanG/MailGo/internal/mailstore"
	"github.com/z1HwanG/MailGo/internal/notify"
	"github.com/z1HwanG/MailGo/internal/smtpsrv"
	"github.com/z1HwanG/MailGo/internal/store"
	"github.com/z1HwanG/MailGo/internal/version"
)

//go:embed static/*
var staticFS embed.FS

var errMessageFileUnavailable = errors.New("message file unavailable")

// Server holds dependencies for the web UI and user-facing API.
type Server struct {
	cfg          config.Config
	db           *store.DB
	mail         *maildir.Store
	messages     *mailstore.Service
	backups      *backup.Service
	inject       *smtpsrv.Injector
	sess         sessionStore
	dkim         *dkim.Manager
	dns          dnsResolver
	regLimiter   regLimiter
	notifier     *notify.Notifier
	opsAlerts    *opsAlertRunner
	mailSync     maildirSyncGate
	restoreMu    sync.Mutex
	messageViews messageViewCache
	certNotAfter func() time.Time
}

type maildirSyncGate struct {
	mu   sync.Mutex
	last map[string]time.Time
}

func (g *maildirSyncGate) due(email string, interval time.Duration) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.last == nil {
		g.last = map[string]time.Time{}
	}
	now := time.Now()
	if last, ok := g.last[email]; ok && now.Sub(last) < interval {
		return false
	}
	g.last[email] = now
	return true
}

// SetTLSCertNotAfter makes metrics and certificate alerts report the currently served certificate.
func (s *Server) SetTLSCertNotAfter(fn func() time.Time) { s.certNotAfter = fn }

func (s *Server) tlsCertNotAfter() time.Time {
	if s.certNotAfter != nil {
		return s.certNotAfter()
	}
	return s.cfg.TLSCertNotAfter
}

// New builds the web server.
func New(cfg config.Config, db *store.DB, mail *maildir.Store, backups *backup.Service, inject *smtpsrv.Injector, dkimMgr *dkim.Manager) *Server {
	s := &Server{
		cfg: cfg, db: db, mail: mail, messages: mailstore.New(db, mail), backups: backups, inject: inject, sess: newDBSessions(db),
		dkim: dkimMgr, dns: net.DefaultResolver, notifier: notify.New(db),
		messageViews: newMessageViewCache(messageViewCacheMaxEntries, messageViewCacheMaxBytes),
	}
	s.opsAlerts = newOpsAlertRunner(cfg, s.notifier, s.collectOpsSnapshot)
	return s
}

// contentSecurityPolicy is the response-level baseline for the embedded Webmail and admin UI.
// style-src keeps the inline styles used by the existing UI and the sandboxed srcdoc mail view.
// data: covers fonts and images embedded in mail. img-src also allows HTTPS and HTTP because the
// srcdoc frame inherits this policy and intersects it with the per-message meta policy, so these
// sources are required for the opt-in remote-image path. Inline scripts and eval are not allowed.
const contentSecurityPolicy = "default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: https: http:; font-src 'self' data:; connect-src 'self'; frame-src 'self'; frame-ancestors 'self'; object-src 'none'; base-uri 'none'; form-action 'self'"

// Handler wires all HTTP routes.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("ok")) })
	mux.HandleFunc("GET /metrics", s.admin(s.opsMetrics))
	mux.HandleFunc("GET /api/version", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"version": version.Version})
	})
	mux.HandleFunc("POST /api/login", s.login)
	mux.HandleFunc("POST /api/register", s.register)
	mux.HandleFunc("GET /api/registration/options", s.registrationOptions)
	mux.HandleFunc("POST /api/logout", s.logout)
	mux.HandleFunc("GET /api/me", s.me)
	mux.HandleFunc("POST /api/switch-mailbox", s.switchMailbox)
	mux.HandleFunc("GET /api/mailboxes", s.listMailboxes)
	mux.HandleFunc("POST /api/password", s.changePassword)
	mux.HandleFunc("GET /api/folders", s.listFolders)
	mux.HandleFunc("POST /api/folders", s.createFolder)
	mux.HandleFunc("DELETE /api/folders", s.deleteFolder)
	mux.HandleFunc("GET /api/messages", s.listMessages)
	mux.HandleFunc("POST /api/messages/batch", s.batchMessages)
	mux.HandleFunc("GET /api/messages/{id}", s.getMessage)
	mux.HandleFunc("PATCH /api/messages/{id}", s.updateMessage)
	mux.HandleFunc("POST /api/messages/{id}/move", s.moveMessage)
	mux.HandleFunc("POST /api/messages/{id}/replied", s.markReplied)
	mux.HandleFunc("GET /api/messages/{id}/attachments/{index}", s.downloadAttachment)
	mux.HandleFunc("DELETE /api/messages/{id}", s.deleteMessage)
	mux.HandleFunc("POST /api/send", s.send)
	mux.HandleFunc("POST /api/drafts", s.saveDraft)
	mux.HandleFunc("DELETE /api/drafts/{id}", s.discardDraft)

	mux.HandleFunc("GET /api/admin/stats", s.admin(s.adminStats))
	mux.HandleFunc("GET /api/admin/users", s.admin(s.adminUsers))
	mux.HandleFunc("POST /api/admin/users", s.admin(s.adminCreateUser))
	mux.HandleFunc("PATCH /api/admin/users/{email}", s.admin(s.adminUpdateUser))
	mux.HandleFunc("DELETE /api/admin/users/{email}", s.admin(s.adminDeleteUser))
	mux.HandleFunc("GET /api/admin/domains", s.admin(s.adminListDomains))
	mux.HandleFunc("POST /api/admin/domains", s.admin(s.adminCreateDomain))
	mux.HandleFunc("PATCH /api/admin/domains/{domain}", s.admin(s.adminUpdateDomain))
	mux.HandleFunc("DELETE /api/admin/domains/{domain}", s.admin(s.adminDeleteDomain))
	mux.HandleFunc("POST /api/admin/domains/{domain}/dkim", s.admin(s.adminGenerateDKIM))
	mux.HandleFunc("GET /api/admin/dns", s.admin(s.adminDNSGuide))
	mux.HandleFunc("GET /api/admin/dns/check", s.admin(s.adminDNSCheck))
	mux.HandleFunc("GET /api/admin/registration", s.admin(s.adminGetRegistration))
	mux.HandleFunc("PUT /api/admin/registration", s.admin(s.adminPutRegistration))
	mux.HandleFunc("POST /api/admin/registration/invite", s.admin(s.adminGenerateInvite))
	mux.HandleFunc("GET /api/admin/notify", s.admin(s.adminGetNotify))
	mux.HandleFunc("PUT /api/admin/notify", s.admin(s.adminPutNotify))
	mux.HandleFunc("POST /api/admin/notify/test", s.admin(s.adminTestNotify))
	mux.HandleFunc("DELETE /api/admin/notify", s.admin(s.adminDeleteNotify))
	mux.HandleFunc("GET /api/admin/queue", s.admin(s.adminListQueue))
	mux.HandleFunc("POST /api/admin/queue/{id}/retry", s.admin(s.adminRetryQueue))
	mux.HandleFunc("DELETE /api/admin/queue/{id}", s.admin(s.adminDeleteQueue))
	mux.HandleFunc("GET /api/admin/backups", s.admin(s.adminListBackups))
	mux.HandleFunc("POST /api/admin/backups", s.admin(withBackupDeadlines(s.adminCreateBackup)))
	mux.HandleFunc("GET /api/admin/backup-settings", s.admin(s.adminGetBackupSettings))
	mux.HandleFunc("PUT /api/admin/backup-settings", s.admin(s.adminPutBackupSettings))
	mux.HandleFunc("DELETE /api/admin/backups/{name}", s.admin(s.adminDeleteBackup))
	mux.HandleFunc("POST /api/admin/backups/{name}/verify", s.admin(withBackupDeadlines(s.adminVerifyBackup)))
	mux.HandleFunc("POST /api/admin/backups/{name}/restore", s.admin(withBackupDeadlines(s.adminRestore)))
	mux.HandleFunc("GET /api/admin/backups/{name}/download", s.admin(withStreamDeadlines(s.adminDownloadBackup)))

	sub, _ := fs.Sub(staticFS, "static")
	fileServer := http.FileServer(http.FS(sub))
	mux.Handle("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		w.Header().Set("Cache-Control", "no-cache")
		if r.URL.Path == "/" || r.URL.Path == "/index.html" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
		}
		fileServer.ServeHTTP(w, r)
	}))
	return s.securityHeaders(s.csrfProtect(mux))
}

// securityHeaders applies the response-level Webmail/admin CSP to every handler.
func (s *Server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", contentSecurityPolicy)
		next.ServeHTTP(w, r)
	})
}

func (s *Server) cachedMessageView(email string, m store.MessageMeta) (parsedMessage, error) {
	key := messageViewCacheKey{owner: email, messageID: m.ID}
	filePath := filepath.Join(s.mail.UserDir(email), filepath.FromSlash(m.RelPath))
	var cachedIdentity os.FileInfo
	if identity, err := os.Stat(filePath); err == nil {
		cachedIdentity = identity
	}
	return s.messageViews.load(key, cachedIdentity, func() (parsedMessage, os.FileInfo, error) {
		rc, err := s.mail.Open(email, m.RelPath)
		if err != nil {
			return parsedMessage{}, nil, fmt.Errorf("%w: %v", errMessageFileUnavailable, err)
		}
		var identity os.FileInfo
		if statter, ok := rc.(interface{ Stat() (os.FileInfo, error) }); ok {
			identity, _ = statter.Stat()
		}
		view, parseErr := parseMessageParts(rc)
		_ = rc.Close()
		return view, identity, parseErr
	})
}

// csrfProtect rejects cross-site browser state-changing requests.
func (s *Server) csrfProtect(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
			if strings.HasPrefix(r.URL.Path, "/api/") && r.Header.Get("X-Requested-With") != "XMLHttpRequest" {
				// Allow non-browser API clients that present Authorization: Bearer <ADMIN_TOKEN>.
				if !s.hasAdminToken(r) {
					writeJSON(w, http.StatusForbidden, map[string]string{"error": "请求缺少 X-Requested-With 头（跨站保护）"})
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) hasAdminToken(r *http.Request) bool {
	token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if token == "" {
		return false
	}
	tokens := s.cfg.AdminTokens
	if len(tokens) == 0 && s.cfg.AdminToken != "" {
		tokens = []string{s.cfg.AdminToken}
	}
	for _, candidate := range tokens {
		if candidate != "" && subtle.ConstantTimeCompare([]byte(token), []byte(candidate)) == 1 {
			return true
		}
	}
	return false
}

// adminClientAllowed restricts admin API access to ADMIN_ALLOW_IPS when configured.
func (s *Server) adminClientAllowed(r *http.Request) bool {
	if len(s.cfg.AdminAllowIPs) == 0 {
		return true
	}
	addr, err := netip.ParseAddr(clientIP(r, s.cfg.TrustedProxies))
	if err != nil {
		return false
	}
	addr = addr.Unmap()
	for _, prefix := range s.cfg.AdminAllowIPs {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, err error) {
	writeJSON(w, code, map[string]string{"error": err.Error()})
}

func logSessionError(action string, err error) {
	log.Printf("%s web session failed: %v", action, err)
}

func writeSessionUnavailable(w http.ResponseWriter, action string, err error) {
	logSessionError(action, err)
	writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "会话服务暂时不可用"})
}

func injectHeaderLine(raw []byte, line string) ([]byte, error) {
	norm := strings.ReplaceAll(string(raw), "\r\n", "\n")
	norm = strings.ReplaceAll(norm, "\n", "\r\n")
	sep := strings.Index(norm, "\r\n\r\n")
	if sep < 0 {
		return raw, errors.New("邮件头格式无效")
	}
	return []byte(norm[:sep] + "\r\n" + line + norm[sep:]), nil
}

func (s *Server) cookieToken(r *http.Request) string {
	c, err := r.Cookie("session")
	if err != nil {
		return ""
	}
	return c.Value
}

func (s *Server) cookieSession(r *http.Request) (sessionEntry, bool, error) {
	token := s.cookieToken(r)
	if token == "" {
		return sessionEntry{}, false, nil
	}
	if s.sess == nil {
		return sessionEntry{}, false, errSessionStoreUnavailable
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	return s.sess.getSession(ctx, token)
}

// isSecureRequest reports whether the client reached MailGO over HTTPS, either directly
// or through a TLS-terminating reverse proxy.
func isSecureRequest(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	proto := strings.ToLower(strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Proto"), ",")[0]))
	return proto == "https"
}

func (s *Server) requireAuth(w http.ResponseWriter, r *http.Request) (sessionEntry, bool) {
	if s.hasAdminToken(r) {
		email := r.Header.Get("X-User-Email")
		email = strings.ToLower(email)
		return sessionEntry{account: email, email: email, isAdmin: true}, true
	}
	e, ok, err := s.cookieSession(r)
	if err != nil {
		writeSessionUnavailable(w, "load", err)
		return sessionEntry{}, false
	}
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "请先登录"})
		return sessionEntry{}, false
	}
	return e, true
}

func (s *Server) admin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.adminClientAllowed(r) {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "admin API is not allowed from this address"})
			return
		}
		if s.hasAdminToken(r) {
			next(w, r)
			return
		}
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
	if json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&body) != nil || body.Email == "" || body.Password == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "邮箱和密码不能为空"})
		return
	}
	ip := clientIP(r, s.cfg.TrustedProxies)
	now := time.Now()
	if !s.regLimiter.allowLogin(ip, now) {
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "登录尝试过于频繁，请 10 分钟后再试"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	email := store.NormalizeLoginEmail(body.Email)
	if s.db != nil && s.db.Pool != nil {
		if n, err := s.db.RecentFailedLoginsByIP(ctx, ip, 10*time.Minute); err != nil {
			log.Printf("login throttle check by ip failed: %v", err)
		} else if n >= 20 {
			log.Printf("login throttled ip=%q email=%q", ip, email)
			writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "登录尝试过于频繁，请 10 分钟后再试"})
			return
		}
		if n, err := s.db.RecentFailedLoginsByAccount(ctx, email, 10*time.Minute); err != nil {
			log.Printf("login throttle check by account failed: %v", err)
		} else if n >= 10 {
			log.Printf("login throttled ip=%q email=%q", ip, email)
			writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "登录尝试过于频繁，请 10 分钟后再试"})
			return
		}
	}
	isAdmin, status, err := s.db.CheckUserCredentials(ctx, email, body.Password)
	if err != nil {
		s.regLimiter.addLoginFail(ip, now)
		if s.db != nil && s.db.Pool != nil {
			if rerr := s.db.RecordLoginAttempt(ctx, ip, email, "failed"); rerr != nil {
				log.Printf("record failed login attempt failed: %v", rerr)
			}
		}
		log.Printf("login failed ip=%q email=%q", ip, email)
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "邮箱或密码错误"})
		return
	}
	if status == "pending" {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "账号正在等待管理员审核"})
		return
	}
	if status == "disabled" {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "账号已被管理员禁用"})
		return
	}
	if status != "active" {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "账号状态异常，请联系管理员"})
		return
	}
	token, err := s.sess.createSession(ctx, email)
	if err != nil {
		writeSessionUnavailable(w, "create", err)
		return
	}
	s.regLimiter.clearLoginFail(ip)
	if s.db != nil && s.db.Pool != nil {
		if rerr := s.db.RecordLoginAttempt(ctx, ip, email, "success"); rerr != nil {
			log.Printf("record successful login attempt failed: %v", rerr)
		}
	}
	secure := isSecureRequest(r)
	http.SetCookie(w, &http.Cookie{
		Name: "session", Value: token, Path: "/", HttpOnly: true,
		Secure: secure, SameSite: http.SameSiteLaxMode, MaxAge: 7 * 24 * 3600,
	})
	s.provisionMailbox(ctx, email)
	writeJSON(w, http.StatusOK, map[string]any{"email": email, "is_admin": isAdmin})
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{Name: "session", Value: "", Path: "/", MaxAge: -1})
	token := s.cookieToken(r)
	if token != "" {
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		var err error
		if s.sess == nil {
			err = errSessionStoreUnavailable
		} else {
			err = s.sess.dropSession(ctx, token)
		}
		if err != nil {
			writeSessionUnavailable(w, "revoke", err)
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	e, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	used, count, _ := s.db.UserUsage(r.Context(), e.email)
	quota, _ := s.db.UserQuota(r.Context(), e.email)
	writeJSON(w, http.StatusOK, map[string]any{
		"email": e.email, "account": e.account, "is_admin": e.isAdmin, "can_switch": e.isAdmin,
		"used_bytes": used, "message_count": count, "quota_bytes": quota,
	})
}

func (s *Server) changePassword(w http.ResponseWriter, r *http.Request) {
	e, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	account := e.account
	if account == "" {
		account = e.email
	}
	var body struct {
		OldPassword string `json:"old_password"`
		NewPassword string `json:"new_password"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&body) != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式错误"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	var err error
	if keep := s.cookieToken(r); keep != "" {
		err = s.db.ChangeUserPasswordKeepingSession(ctx, account, body.OldPassword, body.NewPassword, keep)
	} else {
		err = s.db.ChangeUserPassword(ctx, account, body.OldPassword, body.NewPassword)
	}
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

var protectedFolders = map[string]bool{"inbox": true, "sent": true, "drafts": true, "trash": true}

func validFolderName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if strings.EqualFold(name, "INBOX") {
		return "INBOX", nil
	}
	if name == "" {
		return "", errors.New("文件夹名称不能为空")
	}
	if _, err := maildir.SanitizeFolder(name); err != nil || len([]rune(name)) > 60 || strings.ContainsAny(name, "/\\") {
		return "", errors.New("文件夹名称无效（最多 60 个字符，不能包含斜杠）")
	}
	return strings.TrimPrefix(name, "."), nil
}

func (s *Server) listFolders(w http.ResponseWriter, r *http.Request) {
	e, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	folders, _ := s.db.DistinctFolders(ctx, e.email)
	stats, _ := s.db.FolderStats(ctx, e.email)
	seen := map[string]bool{}
	type folderOut struct {
		Name   string `json:"name"`
		Total  int    `json:"total"`
		Unseen int    `json:"unseen"`
	}
	out := []folderOut{}
	for _, f := range append([]string{"INBOX", "Sent", "Drafts", "Trash"}, folders...) {
		if seen[f] {
			continue
		}
		seen[f] = true
		st := stats[f]
		out = append(out, folderOut{Name: f, Total: st.Total, Unseen: st.Unseen})
	}
	writeJSON(w, http.StatusOK, map[string]any{"folders": out})
}

func (s *Server) createFolder(w http.ResponseWriter, r *http.Request) {
	e, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	var body struct {
		Name string `json:"name"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 32<<10)).Decode(&body) != nil {
		writeErr(w, http.StatusBadRequest, errors.New("请求格式错误"))
		return
	}
	name, err := validFolderName(body.Name)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	if _, err := s.db.EnsureMailbox(ctx, e.email, name); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	_ = s.mail.EnsureFolder(e.email, name)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "name": name})
}

func (s *Server) deleteFolder(w http.ResponseWriter, r *http.Request) {
	e, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	name, err := validFolderName(r.URL.Query().Get("name"))
	if err != nil || protectedFolders[strings.ToLower(name)] {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "系统文件夹不能删除"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	rels, err := s.db.DeleteFolderMailbox(ctx, e.email, name)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	for _, rel := range rels {
		_ = s.mail.Remove(e.email, rel)
	}
	_ = s.mail.RemoveFolder(e.email, name)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

type maildirSyncStats struct {
	Indexed   int `json:"indexed_messages"`
	Updated   int `json:"updated_messages"`
	Unchanged int `json:"unchanged_messages"`
	Skipped   int `json:"skipped_files"`
	Failed    int `json:"index_failures"`
}

func (s *Server) syncMaildir(ctx context.Context, email string) (maildirSyncStats, error) {
	var stats maildirSyncStats
	rows, err := s.db.ListAllUserMessages(ctx, email)
	if err != nil {
		stats.Failed++
		return stats, fmt.Errorf("读取邮件索引失败: %w", err)
	}
	known := map[string]store.MessageMeta{}
	for _, r := range rows {
		known[r.RelPath] = r
	}
	seen := map[string]bool{}
	root := s.mail.UserDir(email)
	var errs []error
	fail := func(syncErr error) {
		stats.Failed++
		if len(errs) < 5 {
			errs = append(errs, syncErr)
		}
	}
	_ = filepath.Walk(root, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			fail(fmt.Errorf("%s: %w", path, walkErr))
			return nil
		}
		if info == nil || info.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			fail(fmt.Errorf("%s: %w", path, err))
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		if isMaildirTmpPath(relSlash) {
			if strings.HasPrefix(info.Name(), ".mailgo-delete-") {
				log.Printf("maildir orphan: staged deleted file remains for %s at %s", email, relSlash)
			}
			stats.Skipped++
			return nil
		}
		if bounceStem, ok := maildir.ParseBounceFileName(info.Name()); ok {
			if _, knownFile := known[relSlash]; !knownFile {
				delivered, checkErr := s.db.HasDeliveredBounceFile(ctx, email, bounceStem)
				if checkErr != nil {
					fail(fmt.Errorf("%s: bounce index check failed: %w", relSlash, checkErr))
					return nil
				}
				if !delivered {
					// Dedicated DSN filename ownership: only a committed worker delivery may
					// publish a bounce. Pending, cancelled, or orphaned unfinished files stay
					// invisible to normal Maildir sync. Explicit restore reindexing bypasses
					// this path so backups remain restorable without queue tables.
					stats.Skipped++
					return nil
				}
			}
		}
		seen[relSlash] = true
		folder := inferFolderFromRel(relSlash)
		if existing, ok := known[relSlash]; ok {
			flags := maildir.FlagsFromRelPath(relSlash)
			merged := mergeFlags(existing.Flags, flags)
			changed := false
			hadError := false
			if !sameStrings(existing.Flags, merged) {
				if err := s.db.UpdateFlags(ctx, email, relSlash, existing.Flags, merged); err != nil {
					hadError = true
					fail(fmt.Errorf("%s: 更新标记失败: %w", relSlash, err))
				} else {
					changed = true
				}
			}
			if hadError {
				return nil
			}
			if changed {
				stats.Updated++
			} else {
				stats.Unchanged++
			}
			return nil
		}
		flags := maildir.FlagsFromRelPath(relSlash)
		if _, err := s.db.InsertMessageAt(ctx, email, folder, relSlash, flags, info.Size()); err != nil {
			fail(fmt.Errorf("%s: 新增邮件索引失败: %w", relSlash, err))
			return nil
		}
		log.Printf("maildir orphan: indexed file without database row for %s at %s", email, relSlash)
		stats.Indexed++
		return nil
	})
	for _, row := range rows {
		if !seen[row.RelPath] {
			log.Printf("maildir orphan: database row %d for %s has no file at %s", row.ID, email, row.RelPath)
		}
	}
	if stats.Failed > len(errs) {
		errs = append(errs, fmt.Errorf("另有 %d 项索引操作失败", stats.Failed-len(errs)))
	}
	return stats, errors.Join(errs...)
}

func isMaildirTmpPath(relSlash string) bool {
	for _, part := range strings.Split(filepath.ToSlash(relSlash), "/") {
		if part == "tmp" {
			return true
		}
	}
	return false
}

const (
	messageSummaryUpdateBatch = 20
	messageSummaryResumeBatch = 10
	messageHeaderUpdateBatch  = 200
)

func (s *Server) cacheListedMessageSummaries(ctx context.Context, email string, messages []store.MessageMeta) (map[int64]store.MessageSummaryCacheUpdate, error) {
	results := make(map[int64]store.MessageSummaryCacheUpdate)
	updates := make([]store.MessageSummaryCacheUpdate, 0, min(messageSummaryUpdateBatch, len(messages)))
	flush := func() error {
		if len(updates) == 0 {
			return nil
		}
		if err := s.db.UpdateMessageSummaryCaches(ctx, email, updates); err != nil {
			return err
		}
		updates = updates[:0]
		return nil
	}
	for _, message := range messages {
		if err := ctx.Err(); err != nil {
			return results, err
		}
		if message.SummaryCachedAt != nil {
			continue
		}
		update := s.messageSummaryCacheUpdate(email, message.ID, message.RelPath, message.SizeBytes, message.Sender, message.Subject)
		results[message.ID] = update
		updates = append(updates, update)
		if len(updates) >= messageSummaryUpdateBatch {
			if err := flush(); err != nil {
				return results, err
			}
		}
	}
	return results, flush()
}

func (s *Server) backfillMessageSummaries(ctx context.Context, email string, limit int) error {
	pending, err := s.db.ListMessagesNeedingSummary(ctx, email, limit)
	if err != nil {
		return err
	}
	if len(pending) == 0 {
		return nil
	}
	updates := make([]store.MessageSummaryCacheUpdate, 0, len(pending))
	for _, item := range pending {
		if err := ctx.Err(); err != nil {
			return err
		}
		updates = append(updates, s.messageSummaryCacheUpdate(
			email, item.ID, item.RelPath, item.SizeBytes, item.Sender, item.Subject,
		))
	}
	return s.db.UpdateMessageSummaryCaches(ctx, email, updates)
}

func (s *Server) backfillMissingHeaders(ctx context.Context, email, folder string) (bool, error) {
	complete := true
	var afterID int64
	for {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		pending, err := s.db.ListMessagesNeedingHeaders(ctx, email, folder, afterID, messageHeaderUpdateBatch)
		if err != nil {
			return false, err
		}
		if len(pending) == 0 {
			return complete, nil
		}
		updates := make([]store.MessageHeaderUpdate, 0, len(pending))
		for _, item := range pending {
			if err := ctx.Err(); err != nil {
				return false, err
			}
			afterID = item.ID
			sender, subject, headerErr := s.readIndexedMessageHeader(email, item.RelPath)
			if headerErr != nil {
				complete = false
				continue
			}
			updates = append(updates, store.MessageHeaderUpdate{
				ID: item.ID, SizeBytes: item.SizeBytes,
				OldSender: item.Sender, OldSubject: item.Subject,
				NewSender: sender, NewSubject: subject,
			})
		}
		if err := s.db.UpdateMessageHeaders(ctx, email, updates); err != nil {
			return false, err
		}
		if len(pending) < messageHeaderUpdateBatch {
			return complete, nil
		}
	}
}

func (s *Server) messageSummaryCacheUpdate(email string, id int64, relPath string, sizeBytes int64, sender, subject string) store.MessageSummaryCacheUpdate {
	update := store.MessageSummaryCacheUpdate{
		ID: id, SizeBytes: sizeBytes, OldSender: sender, OldSubject: subject,
		Sender: sender, Subject: subject,
	}
	rc, err := s.mail.Open(email, relPath)
	if err != nil {
		update.Summary = "(读取失败)"
		return update
	}
	summary, parseErr := parseMessageSummary(rc)
	_ = rc.Close()
	if parseErr != nil {
		update.Summary = "(解析失败)"
		return update
	}
	update.Sender = summary.From
	update.Subject = summary.Subject
	update.UpdateHeaders = true
	update.Summary = summary.Preview
	update.HasAttachment = summary.HasAttachment
	return update
}

func (s *Server) readIndexedMessageHeader(email, relPath string) (string, string, error) {
	rc, err := s.mail.Open(email, relPath)
	if err != nil {
		return "", "", err
	}
	mr, parseErr := mail.CreateReader(rc)
	if parseErr != nil {
		_ = rc.Close()
		return "", "", parseErr
	}
	subject, _ := mr.Header.Subject()
	from := strings.TrimSpace(mr.Header.Get("From"))
	if addrs, addressErr := mr.Header.AddressList("From"); addressErr == nil && len(addrs) > 0 {
		from = addrs[0].String()
	}
	if closeErr := rc.Close(); closeErr != nil {
		return "", "", closeErr
	}
	return from, subject, nil
}

type restoredMessage struct {
	email   string
	relPath string
	folder  string
}

func parseRestoredMessagePath(relSlash string) (restoredMessage, bool) {
	relSlash = filepath.ToSlash(relSlash)
	parts := strings.Split(relSlash, "/")
	if len(parts) != 3 && len(parts) != 4 {
		return restoredMessage{}, false
	}
	email := parts[0]
	if !strings.Contains(email, "@") {
		return restoredMessage{}, false
	}
	if len(parts) == 3 {
		if (parts[1] != "cur" && parts[1] != "new") || parts[2] == "" {
			return restoredMessage{}, false
		}
		return restoredMessage{email: email, relPath: parts[1] + "/" + parts[2], folder: "INBOX"}, true
	}
	if parts[1] == "" || parts[1] == "." || (parts[2] != "cur" && parts[2] != "new") || parts[3] == "" {
		return restoredMessage{}, false
	}
	folder := strings.TrimPrefix(parts[1], ".")
	if folder == "" {
		return restoredMessage{}, false
	}
	return restoredMessage{
		email: email, relPath: parts[1] + "/" + parts[2] + "/" + parts[3], folder: folder,
	}, true
}

func (s *Server) reindexRestoredMaildir(ctx context.Context, paths []string, flagRows []backup.MessageFlagRow) (maildirSyncStats, error) {
	var stats maildirSyncStats
	savedFlags := make(map[string]map[string][]string, len(flagRows))
	for _, row := range flagRows {
		if row.OwnerEmail == "" || row.RelPath == "" {
			continue
		}
		if savedFlags[row.OwnerEmail] == nil {
			savedFlags[row.OwnerEmail] = make(map[string][]string)
		}
		savedFlags[row.OwnerEmail][filepath.ToSlash(row.RelPath)] = row.Flags
	}
	grouped := map[string][]restoredMessage{}
	for _, relPath := range paths {
		message, ok := parseRestoredMessagePath(relPath)
		if !ok {
			stats.Skipped++
			continue
		}
		grouped[message.email] = append(grouped[message.email], message)
	}

	emails := make([]string, 0, len(grouped))
	for email := range grouped {
		emails = append(emails, email)
	}
	sort.Strings(emails)

	var errs []error
	report := func(err error) {
		if len(errs) < 5 {
			errs = append(errs, err)
		}
	}
	for _, email := range emails {
		messages := grouped[email]
		if err := ctx.Err(); err != nil {
			stats.Failed += len(messages)
			report(fmt.Errorf("%s: 恢复索引已取消: %w", email, err))
			continue
		}
		rows, err := s.db.ListAllUserMessages(ctx, email)
		if err != nil {
			stats.Failed += len(messages)
			report(fmt.Errorf("%s: 读取恢复邮件的索引失败: %w", email, err))
			continue
		}
		known := make(map[string]store.MessageMeta, len(rows))
		for _, row := range rows {
			known[row.RelPath] = row
		}
		entries := make([]store.MessageIndexEntry, 0, len(messages))
		inserted, updated := 0, 0
		canceled := false
		for index, message := range messages {
			if err := ctx.Err(); err != nil {
				stats.Failed += len(messages) - index
				report(fmt.Errorf("%s: 恢复索引已取消: %w", email, err))
				canceled = true
				break
			}
			fullPath := filepath.Join(s.mail.UserDir(email), filepath.FromSlash(message.relPath))
			info, err := os.Stat(fullPath)
			if err != nil {
				stats.Failed++
				report(fmt.Errorf("%s/%s: 读取恢复文件失败: %w", email, message.relPath, err))
				continue
			}
			sender, subject, err := s.readMessageHeader(email, message.relPath)
			if err != nil {
				stats.Failed++
				report(fmt.Errorf("%s/%s: 读取邮件头失败: %w", email, message.relPath, err))
				continue
			}
			flags := mergeFlags(maildir.FlagsFromRelPath(message.relPath), savedFlags[email][message.relPath])
			entry := store.MessageIndexEntry{
				Folder: message.folder, RelPath: message.relPath, Flags: flags,
				SizeBytes: info.Size(), Sender: sender, Subject: subject,
			}
			if existing, ok := known[message.relPath]; ok {
				merged := mergeFlags(refreshMaildirFlags(existing.Flags, flags), savedFlags[email][message.relPath])
				entry.Flags = merged
				if !needsRestoreIndexRefresh(existing, message.folder, info.Size(), sender, subject, merged) {
					stats.Unchanged++
					continue
				}
				entries = append(entries, entry)
				updated++
				continue
			}
			entries = append(entries, entry)
			inserted++
		}
		if canceled {
			stats.Failed += len(entries)
			continue
		}
		if len(entries) == 0 {
			continue
		}
		if err := s.db.UpsertMessageIndexes(ctx, email, entries); err != nil {
			stats.Failed += len(entries)
			report(fmt.Errorf("%s: 批量写入恢复邮件索引失败: %w", email, err))
			continue
		}
		stats.Indexed += inserted
		stats.Updated += updated
	}
	if stats.Failed > len(errs) {
		errs = append(errs, fmt.Errorf("另有 %d 项恢复索引操作失败", stats.Failed-len(errs)))
	}
	return stats, errors.Join(errs...)
}

// needsRestoreIndexRefresh reports whether an existing index row must be rewritten after
// its Maildir file was restored. Cached summaries are cleared even when size and headers
// match, because restoring may replace the body with different content of the same size.
func needsRestoreIndexRefresh(existing store.MessageMeta, folder string, size int64, sender, subject string, flags []string) bool {
	if existing.Folder != folder || existing.SizeBytes != size || existing.Sender != sender || existing.Subject != subject {
		return true
	}
	if !sameStrings(existing.Flags, flags) {
		return true
	}
	return existing.SummaryCachedAt != nil || existing.Summary != "" || existing.HasAttachment
}

func (s *Server) readMessageHeader(email, relSlash string) (string, string, error) {
	rc, err := s.mail.Open(email, relSlash)
	if err != nil {
		return "", "", err
	}
	view, parseErr := parseMessageParts(io.LimitReader(rc, 4<<20))
	closeErr := rc.Close()
	if parseErr != nil {
		return "", "", parseErr
	}
	if closeErr != nil {
		return "", "", closeErr
	}
	return view.From, view.Subject, nil
}

func sameStrings(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}

func inferFolderFromRel(relSlash string) string {
	parts := strings.Split(relSlash, "/")
	if len(parts) >= 3 && strings.HasPrefix(parts[len(parts)-3], ".") {
		return strings.TrimPrefix(parts[len(parts)-3], ".")
	}
	if len(parts) >= 3 {
		return strings.TrimPrefix(parts[len(parts)-3], ".")
	}
	return "INBOX"
}

func mergeFlags(a, b []string) []string {
	out := append([]string{}, a...)
	for _, f := range b {
		if !hasFlag(out, f) {
			out = append(out, f)
		}
	}
	return out
}

func refreshMaildirFlags(existing, fromFile []string) []string {
	out := []string{}
	for _, flag := range existing {
		if flag != `\Seen` && flag != `\Flagged` && !hasFlag(out, flag) {
			out = append(out, flag)
		}
	}
	for _, flag := range fromFile {
		if !hasFlag(out, flag) {
			out = append(out, flag)
		}
	}
	return out
}

type messageListItem struct {
	ID         uint32   `json:"id"`
	Subject    string   `json:"subject"`
	From       string   `json:"from"`
	Preview    string   `json:"preview"`
	Flags      []string `json:"flags"`
	Size       int64    `json:"size"`
	Date       string   `json:"date"`
	Attachment bool     `json:"has_attachment"`
}

func (s *Server) listMessages(w http.ResponseWriter, r *http.Request) {
	e, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	folder := q.Get("folder")
	if folder == "" {
		folder = "INBOX"
	}
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	offset, _ := strconv.Atoi(q.Get("offset"))
	if offset < 0 {
		offset = 0
	}
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	warnings := make([]string, 0, 2)
	if s.mailSync.due(e.email, 30*time.Second) {
		if _, err := s.syncMaildir(ctx, e.email); err != nil {
			log.Printf("mailbox index sync failed for %s: %v", e.email, err)
			warnings = append(warnings, "邮箱索引同步未完成，部分邮件可能暂未显示，请稍后刷新。")
		}
	}
	searchQuery := q.Get("q")
	if strings.TrimSpace(searchQuery) != "" {
		headerCtx, cancelHeader := context.WithTimeout(ctx, 30*time.Second)
		complete, err := s.backfillMissingHeaders(headerCtx, e.email, folder)
		if err != nil {
			log.Printf("message header backfill failed for %s/%s: %v", e.email, folder, err)
			warnings = append(warnings, "旧邮件索引回填未完成，当前搜索结果可能不完整，请稍后重试。")
		} else if !complete {
			warnings = append(warnings, "部分旧邮件的索引无法读取，当前搜索结果可能不完整。")
		}
		cancelHeader()
	}
	msgs, total, err := s.db.QueryFolderMessages(ctx, e.email, folder, store.MessageFilter{
		Query:   searchQuery,
		Unread:  q.Get("unread") == "1",
		Starred: q.Get("starred") == "1",
		Offset:  offset,
		Limit:   limit,
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	cached, cacheErr := s.cacheListedMessageSummaries(ctx, e.email, msgs)
	summaryIncomplete := cacheErr != nil
	if cacheErr != nil {
		log.Printf("listed message summary cache failed for %s: %v", e.email, cacheErr)
	}
	if strings.TrimSpace(searchQuery) == "" {
		if err := s.backfillMessageSummaries(ctx, e.email, messageSummaryResumeBatch); err != nil {
			log.Printf("resumable message summary backfill failed for %s: %v", e.email, err)
			summaryIncomplete = true
		}
	}
	if summaryIncomplete {
		warnings = append(warnings, "部分旧邮件摘要尚未回填，列表预览可能不完整，请稍后刷新。")
	}
	out := make([]messageListItem, 0, len(msgs))
	for _, m := range msgs {
		subj := m.Subject
		from := m.Sender
		preview := m.Summary
		hasAtt := m.HasAttachment
		if update, ok := cached[m.ID]; ok {
			if update.UpdateHeaders {
				subj = update.Subject
				from = update.Sender
			}
			preview = update.Summary
			hasAtt = update.HasAttachment
		} else if m.SummaryCachedAt == nil && ctx.Err() == nil {
			s2, f2, p2, hasAtt2 := s.readSummary(e.email, m.RelPath)
			if subj == "" {
				subj = s2
			}
			if from == "" {
				from = f2
			}
			preview = p2
			hasAtt = hasAtt2
		}
		if subj == "" {
			subj = "(无主题)"
		}
		out = append(out, messageListItem{
			ID: uint32(m.ID), Subject: subj, From: from, Preview: preview,
			Flags: m.Flags, Size: m.SizeBytes, Date: m.InternalDate.UTC().Format(time.RFC3339),
			Attachment: hasAtt,
		})
	}
	stats, _ := s.db.FolderStats(ctx, e.email)
	writeJSON(w, http.StatusOK, map[string]any{
		"messages": out, "total": total, "limit": limit, "offset": offset, "stats": stats,
		"warnings": warnings, "partial": len(warnings) > 0,
	})
}

func (s *Server) readSummary(email, rel string) (subj, from, preview string, hasAttachment bool) {
	rc, err := s.mail.Open(email, rel)
	if err != nil {
		return "(读取失败)", "", "", false
	}
	defer rc.Close()
	summary, err := parseMessageSummary(rc)
	if err != nil {
		return "(解析失败)", "", "", false
	}
	return summary.Subject, summary.From, summary.Preview, summary.HasAttachment
}

func (s *Server) getMessage(w http.ResponseWriter, r *http.Request) {
	e, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	m, err := s.messages.GetMessage(ctx, e.email, id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "邮件不存在"})
		return
	}
	view, err := s.cachedMessageView(e.email, m)
	if errors.Is(err, errMessageFileUnavailable) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "文件缺失"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	flags := m.Flags
	if !flagSeen(flags) {
		desiredFlags := toggleFlag(flags, `\Seen`, true)
		if err := s.messages.SetFlags(ctx, e.email, m, desiredFlags); err != nil {
			log.Printf("auto mark-seen for message %d failed: %v", m.ID, err)
		} else {
			flags = desiredFlags
		}
	}
	date := m.InternalDate.UTC().Format(time.RFC3339)
	if view.Date != "" {
		date = view.Date
	}
	if m.Folder == "Drafts" && (view.To == "" || view.Cc == "" || view.Bcc == "") {
		hdrTo, hdrCc, hdrBcc := s.rawDraftAddressHeaders(e.email, m.RelPath)
		if view.To == "" {
			view.To = hdrTo
		}
		if view.Cc == "" {
			view.Cc = hdrCc
		}
		if view.Bcc == "" {
			view.Bcc = hdrBcc
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id": m.ID, "subject": view.Subject, "from": view.From, "to": view.To, "cc": view.Cc,
		"reply_to": view.ReplyTo, "bcc": view.Bcc, "message_id": view.MessageID, "date": date,
		"body": view.Body, "html": view.HTML, "body_truncated": view.Truncated, "folder": m.Folder,
		"auth": view.Auth, "attachments": view.Attachments, "flags": flags, "size": m.SizeBytes,
	})
}

func (s *Server) rawDraftAddressHeaders(email, relPath string) (string, string, string) {
	rc, err := s.mail.Open(email, relPath)
	if err != nil {
		return "", "", ""
	}
	defer rc.Close()
	hdr, err := textproto.NewReader(bufio.NewReader(rc)).ReadMIMEHeader()
	if err != nil {
		return "", "", ""
	}
	return strings.TrimSpace(hdr.Get("To")), strings.TrimSpace(hdr.Get("Cc")), strings.TrimSpace(hdr.Get("Bcc"))
}

func (s *Server) downloadAttachment(w http.ResponseWriter, r *http.Request) {
	e, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	w = applyStreamDeadlines(w, r)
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
				if err := streamAttachmentBody(w, p.Body); err != nil {
					log.Printf("attachment download interrupted for %s/%d: %v", e.email, id, err)
					panic(http.ErrAbortHandler)
				}
				return
			}
			current++
		}
	}
	writeJSON(w, http.StatusNotFound, map[string]string{"error": "附件不存在"})
}

func (s *Server) loadOwnedMessage(ctx context.Context, email, idStr string) (store.MessageMeta, error) {
	id, _ := strconv.ParseInt(idStr, 10, 64)
	return s.messages.GetMessage(ctx, email, id)
}

func (s *Server) updateMessage(w http.ResponseWriter, r *http.Request) {
	e, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	m, err := s.loadOwnedMessage(r.Context(), e.email, r.PathValue("id"))
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "邮件不存在"})
		return
	}
	var body struct {
		Seen    *bool `json:"seen"`
		Flagged *bool `json:"flagged"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 32<<10)).Decode(&body) != nil {
		writeErr(w, http.StatusBadRequest, errors.New("请求格式错误"))
		return
	}
	flags := append([]string{}, m.Flags...)
	if body.Seen != nil {
		flags = toggleFlag(flags, `\Seen`, *body.Seen)
	}
	if body.Flagged != nil {
		flags = toggleFlag(flags, `\Flagged`, *body.Flagged)
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	if err := s.messages.SetFlags(ctx, e.email, m, flags); err != nil {
		if errors.Is(err, store.ErrMaildirPathChanged) {
			writeErr(w, http.StatusConflict, errors.New("邮件状态已更新，请刷新后重试"))
		} else {
			writeErr(w, http.StatusInternalServerError, fmt.Errorf("邮件状态更新失败: %w", err))
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "flags": flags})
}

func (s *Server) moveOneMessage(ctx context.Context, email string, m store.MessageMeta, dest string) error {
	_, err := s.messages.Move(ctx, email, m, dest)
	return err
}

func (s *Server) moveMessage(w http.ResponseWriter, r *http.Request) {
	e, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	var body struct {
		Folder string `json:"folder"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 32<<10)).Decode(&body) != nil {
		writeErr(w, http.StatusBadRequest, errors.New("请求格式错误"))
		return
	}
	dest, err := validFolderName(body.Folder)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	m, err := s.loadOwnedMessage(ctx, e.email, r.PathValue("id"))
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "邮件不存在"})
		return
	}
	if m.Folder == dest {
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	if err := s.moveOneMessage(ctx, e.email, m, dest); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) deleteMessage(w http.ResponseWriter, r *http.Request) {
	e, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	m, err := s.loadOwnedMessage(ctx, e.email, r.PathValue("id"))
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "邮件不存在"})
		return
	}
	permanent := r.URL.Query().Get("permanent") == "1" || m.Folder == "Trash"
	if permanent {
		if err := s.messages.Delete(ctx, e.email, m); err != nil {
			if errors.Is(err, store.ErrMaildirPathChanged) {
				writeErr(w, http.StatusConflict, errors.New("邮件状态已更新，请刷新后重试"))
			} else {
				writeErr(w, http.StatusInternalServerError, fmt.Errorf("删除邮件失败: %w", err))
			}
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "permanent": true})
		return
	}
	if err := s.moveOneMessage(ctx, e.email, m, "Trash"); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "permanent": false})
}

func (s *Server) batchMessages(w http.ResponseWriter, r *http.Request) {
	e, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	var body struct {
		IDs    []int64 `json:"ids"`
		Action string  `json:"action"`
		Value  string  `json:"value"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 256<<10)).Decode(&body) != nil || len(body.IDs) == 0 {
		writeErr(w, http.StatusBadRequest, errors.New("未选择邮件或请求格式错误"))
		return
	}
	if len(body.IDs) > 200 {
		body.IDs = body.IDs[:200]
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	switch body.Action {
	case "read", "unread":
		if err := s.batchSetFlag(ctx, e.email, body.IDs, `\Seen`, body.Action == "read"); err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
	case "star", "unstar":
		if err := s.batchSetFlag(ctx, e.email, body.IDs, `\Flagged`, body.Action == "star"); err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
	case "move":
		dest, err := validFolderName(body.Value)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		for _, id := range body.IDs {
			m, err := s.messages.GetMessage(ctx, e.email, id)
			if err != nil {
				if errors.Is(err, store.ErrMessageNotFound) {
					continue
				}
				writeErr(w, http.StatusInternalServerError, err)
				return
			}
			if m.Folder == dest {
				continue
			}
			if _, err := s.messages.Move(ctx, e.email, m, dest); err != nil {
				log.Printf("batch move for %s message %d failed: %v", e.email, m.ID, err)
				writeErr(w, http.StatusInternalServerError, fmt.Errorf("移动邮件失败: %w", err))
				return
			}
		}
	case "delete":
		for _, id := range body.IDs {
			m, err := s.messages.GetMessage(ctx, e.email, id)
			if err != nil {
				if errors.Is(err, store.ErrMessageNotFound) {
					continue
				}
				writeErr(w, http.StatusInternalServerError, err)
				return
			}
			if m.Folder == "Trash" {
				if err := s.messages.Delete(ctx, e.email, m); err != nil {
					log.Printf("batch delete for %s message %d failed: %v", e.email, m.ID, err)
					writeErr(w, http.StatusInternalServerError, fmt.Errorf("删除邮件失败: %w", err))
					return
				}
			} else {
				if _, err := s.messages.Move(ctx, e.email, m, "Trash"); err != nil {
					log.Printf("batch trash for %s message %d failed: %v", e.email, m.ID, err)
					writeErr(w, http.StatusInternalServerError, fmt.Errorf("移动邮件到回收站失败: %w", err))
					return
				}
			}
		}
	default:
		writeErr(w, http.StatusBadRequest, errors.New("不支持的批量操作"))
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) batchSetFlag(ctx context.Context, email string, ids []int64, flag string, on bool) error {
	for _, id := range ids {
		m, err := s.messages.GetMessage(ctx, email, id)
		if err != nil {
			if errors.Is(err, store.ErrMessageNotFound) {
				continue
			}
			return err
		}
		if err := s.messages.SetFlags(ctx, email, m, toggleFlag(m.Flags, flag, on)); err != nil {
			log.Printf("batch flag update for %s message %d failed: %v", email, m.ID, err)
			return err
		}
	}
	return nil
}

func (s *Server) markReplied(w http.ResponseWriter, r *http.Request) {
	e, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	m, err := s.loadOwnedMessage(r.Context(), e.email, r.PathValue("id"))
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "邮件不存在"})
		return
	}
	flags := toggleFlag(m.Flags, `\Answered`, true)
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	if err := s.db.UpdateFlags(ctx, e.email, m.RelPath, m.Flags, flags); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

type sendFormInput struct {
	To        []string
	Cc        []string
	Bcc       []string
	Subject   string
	Text      string
	HTML      string
	InReplyTo string
	ReplyID   int64
	DraftID   int64
	HTMLRich  bool
}

func (s *Server) parseSendForm(w http.ResponseWriter, r *http.Request) (sendFormInput, []outAttachment, error) {
	return s.parseComposeForm(w, r, true)
}

func (s *Server) parseComposeForm(w http.ResponseWriter, r *http.Request, strictRecipients bool) (sendFormInput, []outAttachment, error) {
	in := sendFormInput{}
	var attachments []outAttachment
	contentType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if strings.HasPrefix(strings.ToLower(contentType), "multipart/") {
		r.Body = http.MaxBytesReader(w, r.Body, 24<<20)
		if err := r.ParseMultipartForm(8 << 20); err != nil {
			return in, nil, errors.New("表单解析失败或附件过大")
		}
		if r.MultipartForm != nil {
			defer r.MultipartForm.RemoveAll()
		}
		parseField := parseRecipientField
		if !strictRecipients {
			parseField = parseDraftRecipientField
		}
		var recipientErr error
		if in.To, recipientErr = parseField(r.FormValue("to")); recipientErr != nil {
			return in, nil, recipientErr
		}
		if in.Cc, recipientErr = parseField(r.FormValue("cc")); recipientErr != nil {
			return in, nil, recipientErr
		}
		if in.Bcc, recipientErr = parseField(r.FormValue("bcc")); recipientErr != nil {
			return in, nil, recipientErr
		}
		in.Subject = strings.TrimSpace(r.FormValue("subject"))
		in.Text = r.FormValue("text")
		in.HTML = r.FormValue("html")
		in.InReplyTo = r.FormValue("in_reply_to")
		in.ReplyID, _ = strconv.ParseInt(r.FormValue("reply_id"), 10, 64)
		in.DraftID, _ = strconv.ParseInt(r.FormValue("draft_id"), 10, 64)
		in.HTMLRich = r.FormValue("is_html") == "1" || in.HTML != ""
		for _, fh := range r.MultipartForm.File["attachments"] {
			f, err := fh.Open()
			if err != nil {
				return in, nil, errors.New("读取附件失败: " + err.Error())
			}
			data, err := io.ReadAll(io.LimitReader(f, maxWebAttachmentBytes+1))
			_ = f.Close()
			if err != nil {
				return in, nil, errors.New("读取附件失败: " + err.Error())
			}
			attachments = append(attachments, outAttachment{
				Filename:    sanitizeAttachmentFilename(fh.Filename),
				ContentType: attachmentContentType(fh.Header.Get("Content-Type"), fh.Filename),
				Data:        data,
			})
		}
	} else {
		var body struct {
			To        []string `json:"to"`
			Cc        []string `json:"cc"`
			Bcc       []string `json:"bcc"`
			Subject   string   `json:"subject"`
			Text      string   `json:"text"`
			HTML      string   `json:"html"`
			InReplyTo string   `json:"in_reply_to"`
			ReplyID   int64    `json:"reply_id"`
			DraftID   int64    `json:"draft_id"`
			IsHTML    bool     `json:"is_html"`
		}
		if json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&body) != nil {
			return in, nil, errors.New("请求格式错误")
		}
		parseField := parseRecipientField
		if !strictRecipients {
			parseField = parseDraftRecipientField
		}
		for _, v := range body.To {
			parsed, err := parseField(v)
			if err != nil {
				return in, nil, err
			}
			in.To = appendUniqueStrings(in.To, parsed...)
		}
		for _, v := range body.Cc {
			parsed, err := parseField(v)
			if err != nil {
				return in, nil, err
			}
			in.Cc = appendUniqueStrings(in.Cc, parsed...)
		}
		for _, v := range body.Bcc {
			parsed, err := parseField(v)
			if err != nil {
				return in, nil, err
			}
			in.Bcc = appendUniqueStrings(in.Bcc, parsed...)
		}
		in.Subject = strings.TrimSpace(body.Subject)
		in.Text = body.Text
		in.HTML = body.HTML
		in.InReplyTo = body.InReplyTo
		in.ReplyID = body.ReplyID
		in.DraftID = body.DraftID
		in.HTMLRich = body.IsHTML || body.HTML != ""
	}
	return in, attachments, validateAttachments(attachments)
}

func validateAttachments(attachments []outAttachment) error {
	var total int64
	for _, a := range attachments {
		total += int64(len(a.Data))
		if len(a.Data) > maxWebAttachmentBytes || total > maxWebAttachmentBytes {
			return errors.New("附件总大小不能超过 16MB")
		}
	}
	return nil
}

func (s *Server) send(w http.ResponseWriter, r *http.Request) {
	e, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	applyUploadDeadlines(w, r)
	in, attachments, err := s.parseSendForm(w, r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if len(in.To) == 0 && len(in.Cc) == 0 && len(in.Bcc) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请至少填写一个收件人、抄送或密送地址"})
		return
	}
	if utf8.RuneCountInString(in.Subject) == 0 {
		in.Subject = "(无主题)"
	}
	// Strip Bcc header (never written) while delivering to Bcc recipients.
	allRecipients := append(append([]string{}, in.To...), in.Cc...)
	allRecipients = append(allRecipients, in.Bcc...)

	bccLine := ""
	if len(in.Bcc) > 0 {
		bccLine = strings.Join(in.Bcc, ", ")
	}

	raw, err := buildRichOutboundMessage(e.email, outboundOptions{
		To: in.To, Cc: in.Cc, Subject: in.Subject, Text: in.Text, HTML: in.HTML, InReplyTo: in.InReplyTo,
	}, attachments)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, errors.New("组装邮件失败: "+err.Error()))
		return
	}
	// Keep Bcc out of delivered copies, but retain it in the sender's Sent copy for record-keeping.
	sentRaw := raw
	if bccLine != "" {
		sentRaw, _ = injectHeaderLine(raw, "Bcc: "+bccLine)
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	// Deliver without Bcc header, then save Sent copy separately so Bcc is visible to the sender only.
	// The hourly send limit is enforced in the same transaction as quota and queue insertion.
	if err := s.inject.DeliverFromWebWithSendLimit(ctx, e.email, allRecipients, "Sent", true, false, raw, s.cfg.SendLimitPerHour); err != nil {
		log.Printf("web send failed: %v", err)
		if errors.Is(err, store.ErrSendRateLimited) {
			log.Printf("web send rate limit exceeded account=%q limit=%d", e.email, s.cfg.SendLimitPerHour)
			if s.notifier != nil {
				s.notifier.NotifySecurityAlert("send_rate_limit", e.email, s.cfg.SendLimitPerHour)
			}
			writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "已达到每小时发送上限，请稍后再试"})
			return
		}
		if errors.Is(err, store.ErrQuotaExceeded) {
			writeErr(w, http.StatusInsufficientStorage, err)
			return
		}
		writeErr(w, http.StatusInternalServerError, errors.New("投递失败: "+err.Error()))
		return
	}
	if rel, size, ferr := s.mail.Deliver(e.email, "Sent", strings.NewReader(string(sentRaw))); ferr == nil {
		_, _ = s.db.InsertMessageAt(ctx, e.email, "Sent", rel, []string{`\Seen`}, size)
	}
	if in.ReplyID > 0 {
		if m, merr := s.db.GetMessageByUID(ctx, e.email, in.ReplyID); merr == nil {
			flags := toggleFlag(m.Flags, `\Answered`, true)
			if err := s.db.UpdateFlags(ctx, e.email, m.RelPath, m.Flags, flags); err != nil {
				log.Printf("mark replied for %s message %d failed: %v", e.email, m.ID, err)
			}
		}
	}
	// Remove the source draft only after delivery succeeded so failures never lose it.
	if in.DraftID > 0 {
		s.deleteDraftByID(e.email, in.DraftID)
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) saveDraft(w http.ResponseWriter, r *http.Request) {
	e, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	applyUploadDeadlines(w, r)
	in, attachments, err := s.parseComposeForm(w, r, false)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	raw, err := buildRichOutboundMessage(e.email, outboundOptions{
		To: in.To, Cc: in.Cc, Subject: in.Subject, Text: in.Text, HTML: in.HTML, InReplyTo: in.InReplyTo,
	}, attachments)
	if err == nil && len(in.Bcc) > 0 {
		raw, err = injectHeaderLine(raw, "Bcc: "+strings.Join(in.Bcc, ", "))
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	rel, size, err := s.mail.Deliver(e.email, "Drafts", strings.NewReader(string(raw)))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	id, err := s.db.InsertMessageAt(ctx, e.email, "Drafts", rel, []string{`\Seen`, `\Draft`}, size)
	if err != nil {
		_ = s.mail.Remove(e.email, rel)
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	// Replace the previous draft only after the new one is safely stored.
	if in.DraftID > 0 && uint32(in.DraftID) != id {
		if old, oerr := s.messages.GetMessage(ctx, e.email, in.DraftID); oerr == nil && old.Folder == "Drafts" {
			if derr := s.messages.Delete(ctx, e.email, old); derr != nil {
				log.Printf("replace draft %d for %s failed: %v", old.ID, e.email, derr)
			}
		}
	}
	_ = s.db.UpdateMessageHeaderIndex(ctx, e.email, rel, e.email, in.Subject)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "id": id})
}

func (s *Server) deleteDraftByID(email string, id int64) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	m, err := s.messages.GetMessage(ctx, email, id)
	if err != nil || m.Folder != "Drafts" {
		return
	}
	if err := s.messages.Delete(ctx, email, m); err != nil {
		log.Printf("delete draft %d for %s failed: %v", id, email, err)
	}
}

func (s *Server) discardDraft(w http.ResponseWriter, r *http.Request) {
	e, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	m, err := s.messages.GetMessage(ctx, e.email, id)
	if err != nil || m.Folder != "Drafts" {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "草稿不存在"})
		return
	}
	if err := s.messages.Delete(ctx, e.email, m); err != nil {
		writeErr(w, http.StatusInternalServerError, fmt.Errorf("删除草稿失败: %w", err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func splitRecipients(raw string) []string {
	out, _ := parseRecipientField(raw)
	return out
}

func parseRecipientField(raw string) ([]string, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	parts := splitRecipientTokens(raw)
	out := make([]string, 0, len(parts))
	seen := map[string]bool{}
	for _, part := range parts {
		parsed, err := mail.ParseAddressList(part)
		if err != nil || len(parsed) == 0 {
			return nil, fmt.Errorf("收件人地址格式无效: %s", part)
		}
		for _, a := range parsed {
			value := strings.ToLower(strings.TrimSpace(a.Address))
			if value != "" && strings.Contains(value, "@") && !seen[value] {
				seen[value] = true
				out = append(out, value)
			} else if value == "" || !strings.Contains(value, "@") {
				return nil, fmt.Errorf("收件人地址格式无效: %s", part)
			}
		}
	}
	return out, nil
}

func splitRecipientTokens(raw string) []string {
	var parts []string
	start, angle, quote, escaped := 0, 0, false, false
	for i, r := range raw {
		if escaped {
			escaped = false
			continue
		}
		if r == '\\' && quote {
			escaped = true
			continue
		}
		if r == '"' {
			quote = !quote
			continue
		}
		if quote {
			continue
		}
		switch r {
		case '<':
			angle++
		case '>':
			if angle > 0 {
				angle--
			}
		case ',', ';', '\n', '\r':
			if angle == 0 {
				if p := strings.TrimSpace(raw[start:i]); p != "" {
					parts = append(parts, p)
				}
				start = i + 1
			}
		}
	}
	if p := strings.TrimSpace(raw[start:]); p != "" {
		parts = append(parts, p)
	}
	return parts
}

func appendUniqueStrings(dst []string, values ...string) []string {
	seen := make(map[string]bool, len(dst)+len(values))
	for _, s := range dst {
		seen[s] = true
	}
	for _, s := range values {
		if !seen[s] {
			seen[s] = true
			dst = append(dst, s)
		}
	}
	return dst
}

func parseDraftRecipientField(raw string) ([]string, error) {
	return splitRecipientTokens(raw), nil
}

func (s *Server) adminStats(w http.ResponseWriter, r *http.Request) {
	stats, err := s.db.ServerStats(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	stats["hostname"] = s.cfg.Hostname
	dkimEnabled := s.cfg.DKIMKeyPath != ""
	if domains, derr := s.db.ListDomains(r.Context()); derr == nil {
		for _, d := range domains {
			if d.DKIMEnabled {
				dkimEnabled = true
				break
			}
		}
	}
	stats["dkim_enabled"] = dkimEnabled
	stats["tls_enabled"] = s.cfg.TLSCertPath != "" && s.cfg.TLSKeyPath != ""
	stats["relay_host"] = s.cfg.RelayHost
	schedule := backup.Schedule{Interval: s.cfg.BackupInterval, Keep: s.cfg.BackupKeep}
	if persisted, err := s.backupSchedule(r.Context()); err == nil {
		schedule = persisted
	}
	stats["backup_keep"] = schedule.Keep
	if schedule.Interval > 0 {
		stats["backup_interval"] = schedule.Interval.String()
	} else {
		stats["backup_interval"] = "已禁用"
	}
	writeJSON(w, http.StatusOK, stats)
}

func (s *Server) adminUsers(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.ListUsers(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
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
	if json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&body) != nil || body.Email == "" || body.Password == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "邮箱和密码不能为空"})
		return
	}
	email := strings.ToLower(strings.TrimSpace(body.Email))
	if !strings.Contains(email, "@") {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "邮箱格式不正确"})
		return
	}
	if len(body.Password) < 8 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "密码长度至少为 8 位"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	if err := s.db.AddUser(ctx, email, body.Password, body.IsAdmin); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	s.provisionMailbox(ctx, email)
	domain := email[strings.LastIndex(email, "@")+1:]
	_ = s.db.AddDomain(ctx, domain)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) adminUpdateUser(w http.ResponseWriter, r *http.Request) {
	e, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	email := strings.ToLower(r.PathValue("email"))
	var body struct {
		IsAdmin  *bool   `json:"is_admin"`
		Password string  `json:"password"`
		QuotaMB  *int64  `json:"quota_mb"`
		Status   *string `json:"status"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&body) != nil {
		writeErr(w, http.StatusBadRequest, errors.New("请求格式错误"))
		return
	}
	if body.QuotaMB != nil {
		if !validQuotaMB(*body.QuotaMB) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "邮箱配额必须是大于 0 且未溢出的整数 MB"})
			return
		}
	}
	if body.Status != nil {
		status := strings.ToLower(strings.TrimSpace(*body.Status))
		if status != "active" && status != "pending" && status != "disabled" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "账号状态无效"})
			return
		}
		if email == e.account && status != "active" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "不能禁用当前登录的账号"})
			return
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	if body.IsAdmin != nil {
		if email == e.account && !*body.IsAdmin {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "不能取消自己的管理员权限"})
			return
		}
		if !*body.IsAdmin {
			if wasAdmin, _ := s.db.UserIsAdmin(ctx, email); wasAdmin {
				admins, _ := s.db.CountAdmins(ctx)
				if admins <= 1 {
					writeJSON(w, http.StatusBadRequest, map[string]string{"error": "至少需要保留一个管理员账号"})
					return
				}
			}
		}
		if err := s.db.SetUserAdmin(ctx, email, *body.IsAdmin); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
	}
	if body.Password != "" {
		var err error
		if keep := s.cookieToken(r); email == e.account && keep != "" {
			err = s.db.AdminResetPasswordKeepingSession(ctx, email, body.Password, keep)
		} else {
			err = s.db.AdminResetPassword(ctx, email, body.Password)
		}
		if err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
	}
	if body.Status != nil {
		status := strings.ToLower(strings.TrimSpace(*body.Status))
		if err := s.db.SetUserStatus(ctx, email, status); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
	}
	if body.QuotaMB != nil {
		if err := s.db.UpdateUserQuota(ctx, email, *body.QuotaMB*1024*1024); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func validQuotaMB(mb int64) bool {
	return mb > 0 && mb <= math.MaxInt64/(1024*1024)
}

func (s *Server) adminDeleteUser(w http.ResponseWriter, r *http.Request) {
	e, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	email := strings.ToLower(r.PathValue("email"))
	if email == e.account {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "不能删除当前登录的账号"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	if err := s.db.DeleteUser(ctx, email); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	_ = os.RemoveAll(s.mail.UserDir(email))
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) adminListDomains(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.ListDomains(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

func (s *Server) adminCreateDomain(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Domain string `json:"domain"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 32<<10)).Decode(&body) != nil || strings.TrimSpace(body.Domain) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "域名不能为空"})
		return
	}
	domain := strings.ToLower(strings.TrimSpace(body.Domain))
	if strings.ContainsAny(domain, " @/") || !strings.Contains(domain, ".") {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "域名格式不正确"})
		return
	}
	if err := s.db.AddDomain(r.Context(), domain); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if s.dkim != nil {
		s.dkim.Invalidate(domain)
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) adminDeleteDomain(w http.ResponseWriter, r *http.Request) {
	domain := strings.ToLower(strings.TrimSpace(r.PathValue("domain")))
	if err := s.db.DeleteDomain(r.Context(), domain); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if s.dkim != nil {
		s.dkim.Invalidate(domain)
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) adminDNSGuide(w http.ResponseWriter, r *http.Request) {
	domain := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("domain")))
	if domain == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "缺少 domain 参数"})
		return
	}
	dkimTXT, dkimErr := "", errors.New("该域名尚未生成 DKIM 密钥")
	selector := s.cfg.DKIMSelector
	if s.dkim != nil {
		if sel, txt, err := s.dkim.PublicKeyFor(domain); err == nil {
			selector, dkimTXT, dkimErr = sel, txt, nil
		}
	}
	if selector == "" {
		selector = "mailgo"
	}
	dkimHost := selector + "._domainkey"
	if dkimErr != nil {
		dkimTXT = "（" + dkimErr.Error() + "，请在域名列表中生成 DKIM 密钥）"
	}
	hostname := s.mailHostFor(domain)
	mxTarget := hostname + "."
	writeJSON(w, http.StatusOK, map[string]any{
		"domain": domain,
		"records": []map[string]string{
			{"type": "A", "host": "mail", "value": hostname, "note": "若 mail." + domain + " 尚未指向本机公网 IP，请将本记录值改为服务器公网 IPv4 地址"},
			{"type": "MX", "host": "@", "value": mxTarget, "note": "优先级建议 10；指向接收邮件的服务器主机名"},
			{"type": "TXT", "host": "@", "value": "v=spf1 mx ~all", "note": "允许本机 MX 发送邮件（SPF）"},
			{"type": "TXT", "host": "_dmarc", "value": "v=DMARC1; p=quarantine; rua=mailto:postmaster@" + domain, "note": "建议先 p=none 观察邮件通过率，稳定后再改为 quarantine"},
			{"type": "TXT", "host": dkimHost, "value": dkimTXT, "note": "DKIM 公钥记录（按发件域名自动签名，selector=" + selector + "）"},
		},
	})
}

func (s *Server) adminListQueue(w http.ResponseWriter, r *http.Request) {
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	items, stats, err := s.db.ListQueue(r.Context(), offset, limit)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "stats": stats})
}

func (s *Server) adminRetryQueue(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	spool, err := s.db.QueueRetrySpool(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	spoolPath, ok := s.safeSpoolPath(spool)
	if !ok {
		writeErr(w, http.StatusBadRequest, errors.New("队列任务的文件路径无效"))
		return
	}
	info, err := os.Stat(spoolPath)
	if err != nil || info.IsDir() {
		writeErr(w, http.StatusBadRequest, errors.New("原始邮件文件不存在，无法重投"))
		return
	}
	if err := s.db.RetryQueueItem(r.Context(), id); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if s.inject != nil && s.inject.Notify != nil {
		s.inject.Notify()
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) adminDeleteQueue(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	spool, err := s.db.DeleteQueueItem(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if spoolPath, ok := s.safeSpoolPath(spool); ok {
		_ = os.Remove(spoolPath)
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) safeSpoolPath(spool string) (string, bool) {
	cleanDir := filepath.Clean(filepath.Join(s.cfg.DataDir, "spool"))
	cleanSpool := filepath.Clean(spool)
	rel, err := filepath.Rel(cleanDir, cleanSpool)
	if err != nil || rel == "." || rel == ".." || filepath.IsAbs(rel) || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return "", false
	}
	return cleanSpool, true
}

func (s *Server) adminListBackups(w http.ResponseWriter, r *http.Request) {
	items, err := s.backups.List()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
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
		if errors.Is(err, backup.ErrBackupEncryptionKeyMissing) {
			writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
			return
		}
		writeErr(w, http.StatusInternalServerError, errors.New("备份失败: "+err.Error()))
		return
	}
	if s.backups != nil {
		s.backups.NotifyScheduleChanged()
	}
	writeJSON(w, http.StatusOK, info)
}

func (s *Server) adminDeleteBackup(w http.ResponseWriter, r *http.Request) {
	if err := s.backups.Remove(r.PathValue("name")); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) adminVerifyBackup(w http.ResponseWriter, r *http.Request) {
	m, err := s.backups.Verify(r.PathValue("name"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "files": len(m.Files), "created_at": m.CreatedAt})
}

func (s *Server) adminDownloadBackup(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	f, err := s.backups.Open(name)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "备份文件不存在"})
		return
	}
	defer f.Close()
	if backup.IsEncryptedArchiveName(name) {
		w.Header().Set("Content-Type", "application/octet-stream")
	} else {
		w.Header().Set("Content-Type", "application/zip")
	}
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, strings.ReplaceAll(name, `"`, "")))
	http.ServeContent(w, r, name, time.Time{}, f)
}

func (s *Server) adminRestore(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !s.restoreMu.TryLock() {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "已有恢复任务正在进行，请稍后重试"})
		return
	}
	defer s.restoreMu.Unlock()
	releaseBackupGate, err := s.backups.AcquireRestore(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	defer releaseBackupGate()

	if _, err := s.backups.Verify(name); err != nil {
		log.Printf("backup restore %s rejected: verify failed: %v", name, err)
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "备份包校验未通过: " + err.Error()})
		return
	}
	rows, err := s.backups.ReadCoreRows(name)
	if err != nil {
		log.Printf("backup restore %s rejected: read core rows failed: %v", name, err)
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "读取备份失败: " + err.Error()})
		return
	}
	flagRows, err := s.backups.ReadMessageFlags(name)
	if err != nil {
		log.Printf("backup restore %s rejected: read message flags failed: %v", name, err)
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "读取邮件标志失败: " + err.Error()})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute)
	defer cancel()

	stage, err := s.backups.StageRestore(ctx, name, s.cfg.MaildirRoot)
	if err != nil {
		log.Printf("backup restore %s failed while staging maildir: %v", name, err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "暂存恢复文件失败: " + err.Error()})
		return
	}
	defer func() {
		if closeErr := stage.Close(); closeErr != nil {
			log.Printf("backup restore %s: staging cleanup failed: %v", name, closeErr)
		}
	}()

	if err := s.db.RestoreCoreRows(ctx, rows); err != nil {
		log.Printf("backup restore %s failed while restoring core rows: %v", name, err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "恢复账号配置失败: " + err.Error()})
		return
	}
	stats, restoreErr := stage.Commit(ctx)
	var mailboxErrs []error
	for _, mb := range rows["mailboxes"] {
		owner, _ := mb["owner_email"].(string)
		folder, _ := mb["name"].(string)
		if owner == "" || folder == "" || strings.ContainsAny(owner, `/\`) || owner == "." || owner == ".." {
			continue
		}
		if _, err := maildir.SanitizeFolder(folder); err != nil {
			mailboxErrs = append(mailboxErrs, err)
			continue
		}
		if err := s.mail.EnsureFolder(owner, folder); err != nil {
			mailboxErrs = append(mailboxErrs, err)
		}
	}
	indexStats, indexErr := s.reindexRestoredMaildir(ctx, stats.RestoredPaths, flagRows)
	// Restored settings may change the backup interval or retention; wake the scheduler
	// only after the Maildir and index are settled so it cannot start mid-restore.
	if s.backups != nil {
		s.backups.NotifyScheduleChanged()
	}
	restoredUsers := 0
	seenUsers := map[string]bool{}
	for _, u := range rows["users"] {
		email, _ := u["email"].(string)
		hash, _ := u["password_hash"].(string)
		if email != "" && hash != "" && !seenUsers[email] {
			seenUsers[email] = true
			restoredUsers++
		}
	}
	restoreFailure := errors.Join(append([]error{restoreErr, indexErr}, mailboxErrs...)...)
	response := map[string]any{
		"ok": true, "restored_users": restoredUsers,
		"restored_files": stats.FilesRestored, "failed_files": stats.FilesFailed,
		"skipped_files":    indexStats.Skipped,
		"indexed_messages": indexStats.Indexed, "updated_messages": indexStats.Updated,
		"unchanged_messages": indexStats.Unchanged, "index_failures": indexStats.Failed,
	}
	if restoreFailure != nil {
		log.Printf("backup restore %s incomplete: %v (restored_files=%d failed_files=%d indexed=%d updated=%d unchanged=%d index_failed=%d)",
			name, restoreFailure, stats.FilesRestored, stats.FilesFailed,
			indexStats.Indexed, indexStats.Updated, indexStats.Unchanged, indexStats.Failed)
		response["ok"] = false
		response["retryable"] = true
		response["error"] = fmt.Sprintf(
			"恢复未完全成功: %v（恢复文件 %d，恢复失败 %d，索引新增 %d，索引更新 %d，无需更新 %d，跳过 %d，索引失败 %d）。可直接重试同一备份以完成剩余恢复。",
			restoreFailure, stats.FilesRestored, stats.FilesFailed, indexStats.Indexed,
			indexStats.Updated, indexStats.Unchanged, indexStats.Skipped, indexStats.Failed)
		writeJSON(w, http.StatusInternalServerError, response)
		return
	}
	log.Printf("backup restore %s completed: users=%d files=%d indexed=%d updated=%d unchanged=%d",
		name, restoredUsers, stats.FilesRestored, indexStats.Indexed, indexStats.Updated, indexStats.Unchanged)
	writeJSON(w, http.StatusOK, response)
}
