package webapi

import (
	"bufio"
	"bytes"
	"io"
	"mime"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	gomessage "github.com/emersion/go-message"
	_ "github.com/emersion/go-message/charset"
	"github.com/emersion/go-message/mail"
	"github.com/emersion/go-message/textproto"
	"github.com/z1HwanG/MailGo/internal/maildir"
)

func textprotoReadHeader(r *bufio.Reader) (textproto.Header, error) {
	return textproto.ReadHeader(r)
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
	Size        int64  `json:"size"`
}

type parsedMessage struct {
	Subject     string
	From        string
	To          string
	Cc          string
	Bcc         string
	ReplyTo     string
	Date        string
	MessageID   string
	InReplyTo   string
	Body        string
	HTML        string
	Truncated   bool
	Auth        string
	Attachments []attachmentInfo
}

type outboundOptions struct {
	To        []string
	Cc        []string
	Subject   string
	Text      string
	HTML      string
	ReplyTo   string
	InReplyTo string
}

func normalizeCRLF(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	return strings.ReplaceAll(s, "\n", "\r\n")
}

func textToHTML(plain string) string {
	esc := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;")
	body := esc.Replace(strings.ReplaceAll(plain, "\r\n", "\n"))
	return "<div>" + strings.ReplaceAll(body, "\n", "<br>\n") + "</div>"
}

func htmlToPlainText(htmlBody string) string {
	var out strings.Builder
	s := htmlBody
	lower := strings.ToLower(s)
	for _, tag := range []string{"script", "style", "head"} {
		for {
			start := strings.Index(strings.ToLower(s), "<"+tag)
			if start < 0 {
				break
			}
			endRel := strings.Index(strings.ToLower(s[start:]), "</"+tag+">")
			if endRel < 0 {
				s = s[:start]
				break
			}
			s = s[:start] + s[start+endRel+len(tag)+3:]
			lower = strings.ToLower(s)
		}
	}
	_ = lower
	for i := 0; i < len(s); i++ {
		if s[i] != '<' {
			out.WriteByte(s[i])
			continue
		}
		j := strings.IndexByte(s[i:], '>')
		if j < 0 {
			break
		}
		trimmed := strings.ToLower(strings.TrimSpace(s[i+1 : i+j]))
		fields := strings.Fields(trimmed)
		tagName := ""
		if len(fields) > 0 {
			tagName = fields[0]
		}
		switch {
		case strings.HasPrefix(trimmed, "/p"), strings.HasPrefix(trimmed, "p "),
			strings.HasPrefix(trimmed, "/div"), strings.HasPrefix(trimmed, "div "),
			strings.HasPrefix(trimmed, "br"), strings.HasPrefix(trimmed, "/tr"), strings.HasPrefix(trimmed, "li"):
			out.WriteByte('\n')
		case strings.HasPrefix(trimmed, "/h"), strings.HasPrefix(trimmed, "h"):
			if tagName != "head" {
				out.WriteByte('\n')
			}
		}
		i += j
	}
	replacer := strings.NewReplacer("&nbsp;", " ", "&lt;", "<", "&gt;", ">", "&quot;", `"`, "&#39;", "'", "&amp;", "&")
	lines := strings.Split(strings.ReplaceAll(out.String(), "\r", ""), "\n")
	var clean []string
	emptyRun := 0
	for _, line := range lines {
		line = strings.TrimSpace(replacer.Replace(line))
		if line == "" {
			emptyRun++
			if emptyRun > 1 {
				continue
			}
		} else {
			emptyRun = 0
		}
		clean = append(clean, line)
	}
	return strings.TrimSpace(strings.Join(clean, "\n"))
}

func parseAddressList(header string) []string {
	if strings.TrimSpace(header) == "" {
		return nil
	}
	addrs, err := mail.ParseAddressList(header)
	if err != nil {
		return splitRecipients(header)
	}
	out := make([]string, 0, len(addrs))
	for _, a := range addrs {
		if a != nil && a.Address != "" {
			out = append(out, strings.ToLower(strings.TrimSpace(a.Address)))
		}
	}
	return out
}

func addressHeader(addrs []string) []*mail.Address {
	out := make([]*mail.Address, 0, len(addrs))
	for _, raw := range addrs {
		for _, part := range splitRecipients(raw) {
			parsed, err := mail.ParseAddress(part)
			if err == nil && parsed.Address != "" {
				out = append(out, parsed)
				continue
			}
			out = append(out, &mail.Address{Address: part})
		}
	}
	return out
}

func buildOutboundMessage(from string, to []string, subject, text string, attachments []outAttachment) ([]byte, error) {
	return buildRichOutboundMessage(from, outboundOptions{To: to, Subject: subject, Text: text}, attachments)
}

func buildRichOutboundMessage(from string, opts outboundOptions, attachments []outAttachment) ([]byte, error) {
	text := strings.ReplaceAll(opts.Text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	htmlBody := strings.TrimSpace(opts.HTML)
	if htmlBody == "" {
		htmlBody = textToHTML(text)
	}
	if strings.TrimSpace(text) == "" {
		text = htmlToPlainText(htmlBody)
	}

	h := mail.Header{}
	h.SetAddressList("From", []*mail.Address{{Address: from}})
	if len(opts.To) > 0 {
		h.SetAddressList("To", addressHeader(opts.To))
	}
	if len(opts.Cc) > 0 {
		h.SetAddressList("Cc", addressHeader(opts.Cc))
	}
	h.SetSubject(opts.Subject)
	h.SetDate(time.Now())
	h.SetMessageID(strconv.FormatInt(time.Now().UnixNano(), 10) + "@mailgo")
	if rt := strings.TrimSpace(opts.ReplyTo); rt != "" {
		h.SetAddressList("Reply-To", []*mail.Address{{Address: rt}})
	}
	if irt := strings.TrimSpace(opts.InReplyTo); irt != "" {
		h.Set("In-Reply-To", irt)
		refs := strings.TrimSpace(irt)
		h.Set("References", refs)
	}

	var raw bytes.Buffer
	if len(attachments) == 0 && strings.TrimSpace(htmlBody) == textToHTML(text) {
		// Plain text message without attachments: keep it compact and universally readable.
		h.Set("MIME-Version", "1.0")
		h.Set("Content-Type", "text/plain; charset=utf-8")
		h.Set("Content-Transfer-Encoding", "8bit")
		var hdrBuf bytes.Buffer
		if err := textproto.WriteHeader(&hdrBuf, h.Header.Header); err != nil {
			return nil, err
		}
		raw.Write(hdrBuf.Bytes())
		raw.WriteString("\r\n")
		raw.WriteString(normalizeCRLF(text))
		return raw.Bytes(), nil
	}

	mw, err := mail.CreateWriter(&raw, h)
	if err != nil {
		return nil, err
	}
	altWriter, err := mw.CreateInline()
	if err != nil {
		return nil, err
	}
	plainHeader := mail.InlineHeader{}
	plainHeader.SetContentType("text/plain", map[string]string{"charset": "utf-8"})
	pw, err := altWriter.CreatePart(plainHeader)
	if err != nil {
		return nil, err
	}
	if _, err := io.WriteString(pw, text); err != nil {
		return nil, err
	}
	if err := pw.Close(); err != nil {
		return nil, err
	}
	htmlHeader := mail.InlineHeader{}
	htmlHeader.SetContentType("text/html", map[string]string{"charset": "utf-8"})
	hw, err := altWriter.CreatePart(htmlHeader)
	if err != nil {
		return nil, err
	}
	if _, err := io.WriteString(hw, htmlBody); err != nil {
		return nil, err
	}
	if err := hw.Close(); err != nil {
		return nil, err
	}
	if err := altWriter.Close(); err != nil {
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

func parseMessageParts(r io.Reader) (parsedMessage, error) {
	mr, err := mail.CreateReader(r)
	if err != nil {
		return parsedMessage{}, err
	}
	view := parsedMessage{Attachments: []attachmentInfo{}}
	view.Subject, _ = mr.Header.Subject()
	view.From = strings.TrimSpace(mr.Header.Get("From"))
	if addrs, err := mr.Header.AddressList("From"); err == nil && len(addrs) > 0 {
		view.From = addrs[0].String()
	}
	if addrs, err := mr.Header.AddressList("To"); err == nil && len(addrs) > 0 {
		parts := make([]string, 0, len(addrs))
		for _, a := range addrs {
			parts = append(parts, a.String())
		}
		view.To = strings.Join(parts, ", ")
	}
	if addrs, err := mr.Header.AddressList("Cc"); err == nil && len(addrs) > 0 {
		parts := make([]string, 0, len(addrs))
		for _, a := range addrs {
			parts = append(parts, a.String())
		}
		view.Cc = strings.Join(parts, ", ")
	}
	if addrs, err := mr.Header.AddressList("Bcc"); err == nil && len(addrs) > 0 {
		parts := make([]string, 0, len(addrs))
		for _, a := range addrs {
			parts = append(parts, a.Address)
		}
		view.Bcc = strings.Join(parts, ", ")
	}
	if addrs, err := mr.Header.AddressList("Reply-To"); err == nil && len(addrs) > 0 {
		view.ReplyTo = addrs[0].Address
	}
	view.MessageID = strings.TrimSpace(mr.Header.Get("Message-Id"))
	view.InReplyTo = strings.TrimSpace(mr.Header.Get("In-Reply-To"))
	if d, err := mr.Header.Date(); err == nil && !d.IsZero() {
		view.Date = d.UTC().Format(time.RFC3339)
	}
	view.Auth = mr.Header.Get("Authentication-Results")
	attachmentIndex := 0
	for {
		p, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		// Keep any part already delivered alongside an UnknownCharset/Encoding warning.
		if err != nil && (p == nil || (!gomessage.IsUnknownCharset(err) && !gomessage.IsUnknownEncoding(err))) {
			if view.Body == "" && view.HTML == "" && len(view.Attachments) == 0 {
				return view, err
			}
			break
		}
		if filename, contentType, ok := attachmentMeta(p); ok {
			if filename == "" {
				filename = "attachment"
			}
			size, _ := io.Copy(io.Discard, p.Body)
			view.Attachments = append(view.Attachments, attachmentInfo{
				Index: attachmentIndex, Filename: filename, ContentType: contentType, Size: size,
			})
			attachmentIndex++
			continue
		}
		if h, ok := p.Header.(*mail.InlineHeader); ok {
			ct, ctParams, _ := h.ContentType()
			ct = strings.ToLower(ct)
			if strings.HasPrefix(ct, "text/plain") || ct == "text" {
				if view.Body == "" {
					text, truncated := readTextPart(p.Body, ctParams["charset"])
					view.Body = text
					view.Truncated = view.Truncated || truncated
				}
				_, _ = io.Copy(io.Discard, p.Body)
				continue
			}
			if ct == "text/html" && view.HTML == "" {
				htmlBody, truncated := readTextPart(p.Body, ctParams["charset"])
				view.HTML = htmlBody
				view.Truncated = view.Truncated || truncated
				_, _ = io.Copy(io.Discard, p.Body)
				continue
			}
		}
		_, _ = io.Copy(io.Discard, p.Body)
	}
	return view, nil
}

const maxTextPartBytes = 8 << 20
const maxPreviewSourceBytes = 256 << 10

func readTextPart(r io.Reader, _ string) (string, bool) {
	return readLimitedText(r, maxTextPartBytes)
}

func readLimitedText(r io.Reader, limit int64) (string, bool) {
	b, _ := io.ReadAll(io.LimitReader(r, limit+1))
	truncated := int64(len(b)) > limit
	if truncated {
		b = b[:limit]
	}
	return strings.ToValidUTF8(string(b), "�"), truncated
}

type messageSummary struct {
	Subject       string
	From          string
	Preview       string
	HasAttachment bool
}

// parseMessageSummary extracts list metadata while reading only a small prefix of each text part.
// Attachment bodies are skipped without allocating or decoding their full contents.
func parseMessageSummary(r io.Reader) (messageSummary, error) {
	mr, err := mail.CreateReader(r)
	if err != nil {
		return messageSummary{}, err
	}
	summary := messageSummary{}
	summary.Subject, _ = mr.Header.Subject()
	summary.From = strings.TrimSpace(mr.Header.Get("From"))
	if addrs, err := mr.Header.AddressList("From"); err == nil && len(addrs) > 0 {
		summary.From = addrs[0].String()
	}

	var plainBody, htmlBody string
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil && (part == nil || (!gomessage.IsUnknownCharset(err) && !gomessage.IsUnknownEncoding(err))) {
			return summary, err
		}
		if part == nil {
			continue
		}
		if _, _, ok := attachmentMeta(part); ok {
			summary.HasAttachment = true
			continue
		}
		if h, ok := part.Header.(*mail.InlineHeader); ok {
			contentType, _, _ := h.ContentType()
			contentType = strings.ToLower(contentType)
			if strings.HasPrefix(contentType, "text/plain") || contentType == "text" {
				if plainBody == "" {
					plainBody, _ = readLimitedText(part.Body, maxPreviewSourceBytes)
				}
				continue
			}
			if contentType == "text/html" && htmlBody == "" {
				htmlBody, _ = readLimitedText(part.Body, maxPreviewSourceBytes)
				continue
			}
		}
	}

	body := plainBody
	if body == "" && htmlBody != "" {
		body = htmlToPlainText(htmlBody)
	}
	summary.Preview = summarizePreview(body)
	return summary, nil
}

func summarizePreview(body string) string {
	body = stripPreviewHeaderBlock(body)
	body = strings.Join(strings.Fields(body), " ")
	runes := []rune(body)
	if len(runes) > 110 {
		return string(runes[:110]) + "…"
	}
	return body
}

var previewHeaderFields = map[string]bool{
	"from": true, "to": true, "cc": true, "bcc": true, "subject": true, "date": true,
	"sender": true, "reply-to": true, "message-id": true, "in-reply-to": true, "references": true,
	"mime-version": true, "content-type": true, "content-transfer-encoding": true,
	"content-disposition": true, "content-id": true, "content-description": true,
	"received": true, "return-path": true, "delivered-to": true, "received-spf": true,
	"authentication-results": true, "dkim-signature": true, "arc-seal": true,
	"arc-message-signature": true, "arc-authentication-results": true,
	"list-id": true, "list-unsubscribe": true, "list-subscribe": true, "list-post": true,
	"list-help": true, "list-archive": true, "precedence": true, "priority": true,
	"importance": true, "user-agent": true, "comments": true, "keywords": true,
}

// stripPreviewHeaderBlock removes a leading raw-message header block only when it is
// clearly separated from a non-empty body by a blank line and contains at least two
// standard header fields. Ambiguous or header-only text is preserved unchanged.
func stripPreviewHeaderBlock(body string) string {
	if body == "" {
		return body
	}
	normalized := strings.ReplaceAll(strings.ReplaceAll(body, "\r\n", "\n"), "\r", "\n")
	lines := strings.Split(normalized, "\n")
	start := 0
	for start < len(lines) && strings.TrimSpace(lines[start]) == "" {
		start++
	}
	if start >= len(lines) {
		return body
	}
	headerCount := 0
	inHeader := false
	for i := start; i < len(lines); i++ {
		line := lines[i]
		if strings.TrimSpace(line) == "" {
			if headerCount < 2 || !hasPreviewBody(lines[i+1:]) {
				return body
			}
			return strings.Join(lines[i+1:], "\n")
		}
		if line[0] == ' ' || line[0] == '\t' {
			if !inHeader {
				return body
			}
			continue
		}
		colon := strings.IndexByte(line, ':')
		if colon <= 0 {
			return body
		}
		name := strings.ToLower(strings.TrimSpace(line[:colon]))
		if strings.ContainsAny(name, " \t") || !previewHeaderFields[name] {
			return body
		}
		headerCount++
		inHeader = true
	}
	return body
}

func hasPreviewBody(lines []string) bool {
	for _, line := range lines {
		if strings.TrimSpace(line) != "" {
			return true
		}
	}
	return false
}

func streamAttachmentBody(w io.Writer, body io.Reader) error {
	_, err := io.Copy(w, body)
	return err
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

func flagSeen(flags []string) bool { return hasFlag(flags, `\Seen`) }

func hasFlag(flags []string, target string) bool {
	for _, f := range flags {
		if strings.EqualFold(f, target) {
			return true
		}
	}
	return false
}

func toggleFlag(flags []string, target string, on bool) []string {
	out := make([]string, 0, len(flags)+1)
	for _, f := range flags {
		if !strings.EqualFold(f, target) {
			out = append(out, f)
		}
	}
	if on {
		out = append(out, target)
	}
	return out
}

func previewHeaders(m *maildir.Store, email, rel string) (string, string) {
	rc, err := m.Open(email, rel)
	if err != nil {
		return "(读取失败)", ""
	}
	defer rc.Close()
	tpHdr, err := textprotoReadHeader(bufio.NewReader(io.LimitReader(rc, 32<<10)))
	if err != nil {
		return "(无主题)", ""
	}
	mh := mail.Header{Header: gomessage.Header{Header: tpHdr}}
	subj, _ := mh.Subject()
	if subj == "" {
		subj = "(无主题)"
	}
	from := tpHdr.Get("From")
	return subj, from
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
