package webapi

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/z1HwanG/MailGo/internal/store"
)

type regSettings struct {
	Enabled         bool
	InviteCode      string
	InviteLimit     int
	InviteUsed      int
	RequireApproval bool
	MaxUsers        int
}

var loadRegistrationSettings = func(ctx context.Context, s *Server) (regSettings, error) {
	return s.registrationSettings(ctx)
}

func (s *Server) registrationSettings(ctx context.Context) (regSettings, error) {
	values, err := s.db.GetSettings(ctx)
	if err != nil {
		return regSettings{}, err
	}
	maxUsers, _ := strconv.Atoi(values[store.SettingRegistrationMaxUsers])
	inviteLimit, _ := strconv.Atoi(values[store.SettingRegistrationInviteLimit])
	inviteUsed, _ := strconv.Atoi(values[store.SettingRegistrationInviteUsed])
	return regSettings{
		Enabled:         values[store.SettingRegistrationEnabled] == "true",
		InviteCode:      values[store.SettingRegistrationInvite],
		InviteLimit:     inviteLimit,
		InviteUsed:      inviteUsed,
		RequireApproval: values[store.SettingRegistrationApproval] == "true",
		MaxUsers:        maxUsers,
	}, nil
}

func (s *Server) provisionMailbox(ctx context.Context, email string) {
	for _, folder := range []string{"INBOX", "Sent", "Drafts", "Trash"} {
		_, _ = s.db.EnsureMailbox(ctx, email, folder)
		_ = s.mail.EnsureFolder(email, folder)
	}
}

var (
	localPartRe  = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{1,30}[a-z0-9]$`)
	reservedName = map[string]bool{
		"admin": true, "administrator": true, "postmaster": true, "abuse": true,
		"root": true, "hostmaster": true, "webmaster": true, "security": true,
		"noreply": true, "no-reply": true, "mailer-daemon": true, "support": true,
	}
)

// validateRegistrationEmail checks format and reserved local parts.
func validateRegistrationEmail(email string) (local, domain string, err error) {
	email = strings.ToLower(strings.TrimSpace(email))
	at := strings.LastIndex(email, "@")
	if at <= 0 || at == len(email)-1 || strings.Count(email, "@") != 1 {
		return "", "", errors.New("邮箱格式不正确")
	}
	local, domain = email[:at], email[at+1:]
	if !localPartRe.MatchString(local) || strings.Contains(local, "..") {
		return "", "", errors.New("邮箱前缀需为 3-32 位小写字母、数字或 . _ -，且以字母或数字开头结尾")
	}
	if reservedName[local] {
		return "", "", errors.New("该邮箱前缀为系统保留名称，请更换")
	}
	if strings.ContainsAny(domain, " /\\") || !strings.Contains(domain, ".") {
		return "", "", errors.New("邮箱域名格式不正确")
	}
	return local, domain, nil
}

// validateRegistrationPassword enforces the minimum password policy.
func validateRegistrationPassword(password, local string) error {
	if len(password) < 8 {
		return errors.New("密码长度至少为 8 位")
	}
	if len(password) > 128 {
		return errors.New("密码长度不能超过 128 位")
	}
	hasLetter, hasDigit := false, false
	for _, r := range password {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z':
			hasLetter = true
		case r >= '0' && r <= '9':
			hasDigit = true
		}
	}
	if !hasLetter || !hasDigit {
		return errors.New("密码需同时包含字母和数字")
	}
	if strings.EqualFold(password, local) {
		return errors.New("密码不能与邮箱前缀相同")
	}
	return nil
}

func parseClientIPValue(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if host, _, err := net.SplitHostPort(raw); err == nil {
		raw = host
	}
	ip := net.ParseIP(raw)
	if ip == nil {
		return ""
	}
	return ip.String()
}

func isTrustedProxyIP(ip net.IP, trustedProxies []netip.Prefix) bool {
	if ip == nil {
		return false
	}
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return false
	}
	addr = addr.Unmap()
	for _, prefix := range trustedProxies {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}

// clientIP returns the normalized client address. Forwarded headers are honored only when
// the direct peer matches an explicitly configured trusted reverse proxy; by default the
// direct TCP peer is used. SMTP and IMAP always use their TCP peer address instead.
func clientIP(r *http.Request, trustedProxies []netip.Prefix) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = strings.TrimSpace(r.RemoteAddr)
	}
	peer := net.ParseIP(host)
	if isTrustedProxyIP(peer, trustedProxies) {
		if realIP := parseClientIPValue(r.Header.Get("X-Real-IP")); realIP != "" {
			return realIP
		}
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			parts := strings.Split(xff, ",")
			if last := parseClientIPValue(parts[len(parts)-1]); last != "" {
				return last
			}
		}
	}
	if peer != nil {
		return peer.String()
	}
	return host
}

// regLimiter is a small in-memory sliding-window limiter keyed by client IP.
type regLimiter struct {
	mu       sync.Mutex
	attempts map[string][]time.Time
	created  map[string][]time.Time
}

func pruneWindow(events []time.Time, now time.Time, window time.Duration) []time.Time {
	cutoff := now.Add(-window)
	i := 0
	for i < len(events) && events[i].Before(cutoff) {
		i++
	}
	return events[i:]
}

func (l *regLimiter) allowAttempt(ip string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.attempts == nil {
		l.attempts = map[string][]time.Time{}
	}
	l.attempts[ip] = pruneWindow(l.attempts[ip], now, 10*time.Minute)
	return len(l.attempts[ip]) < 10
}

func (l *regLimiter) addAttempt(ip string, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.attempts == nil {
		l.attempts = map[string][]time.Time{}
	}
	l.attempts[ip] = append(l.attempts[ip], now)
}

func (l *regLimiter) allowCreate(ip string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.created == nil {
		l.created = map[string][]time.Time{}
	}
	l.created[ip] = pruneWindow(l.created[ip], now, time.Hour)
	return len(l.created[ip]) < 3
}

func (l *regLimiter) addCreate(ip string, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.created == nil {
		l.created = map[string][]time.Time{}
	}
	l.created[ip] = append(l.created[ip], now)
}

// allowLogin throttles repeated failed logins per client IP (20 failures / 10 minutes).
func (l *regLimiter) allowLogin(ip string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.attempts == nil {
		l.attempts = map[string][]time.Time{}
	}
	key := "login:" + ip
	l.attempts[key] = pruneWindow(l.attempts[key], now, 10*time.Minute)
	return len(l.attempts[key]) < 20
}

func (l *regLimiter) addLoginFail(ip string, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.attempts == nil {
		l.attempts = map[string][]time.Time{}
	}
	key := "login:" + ip
	l.attempts[key] = append(l.attempts[key], now)
}

func (l *regLimiter) clearLoginFail(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.attempts, "login:"+ip)
}

var listPublicRegistrationDomains = func(ctx context.Context, s *Server) ([]store.RegistrationDomain, error) {
	return s.db.ListRegistrationDomains(ctx)
}

func (s *Server) registrationOptions(w http.ResponseWriter, r *http.Request) {
	settings, err := loadRegistrationSettings(r.Context(), s)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	domains, err := listPublicRegistrationDomains(r.Context(), s)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	enabledCount := 0
	for _, d := range domains {
		if d.RegistrationEnabled {
			enabledCount++
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled":           enabledCount > 0,
		"domains":           domains,
		"invite_required":   settings.InviteCode != "",
		"approval_required": settings.RequireApproval,
	})
}

func (s *Server) register(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r, s.cfg.TrustedProxies)
	now := time.Now()
	if !s.regLimiter.allowAttempt(ip, now) {
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "操作过于频繁，请稍后再试"})
		return
	}
	s.regLimiter.addAttempt(ip, now)

	var body struct {
		Email      string `json:"email"`
		Password   string `json:"password"`
		InviteCode string `json:"invite_code"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&body) != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式错误"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	settings, err := s.registrationSettings(ctx)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	local, domain, err := validateRegistrationEmail(body.Email)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err := validateRegistrationPassword(body.Password, local); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	enabled, err := s.db.DomainRegistrationEnabled(ctx, domain)
	if err != nil || !enabled {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "该域名未开放注册"})
		return
	}
	if settings.InviteCode != "" {
		got := strings.TrimSpace(body.InviteCode)
		if subtle.ConstantTimeCompare([]byte(got), []byte(settings.InviteCode)) != 1 {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": store.ErrInviteInvalid.Error()})
			return
		}
		if settings.InviteLimit > 0 && settings.InviteUsed >= settings.InviteLimit {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": store.ErrInviteExhausted.Error()})
			return
		}
	}
	if settings.MaxUsers > 0 {
		count, cerr := s.db.CountUsers(ctx)
		if cerr != nil {
			writeErr(w, http.StatusInternalServerError, cerr)
			return
		}
		if count >= settings.MaxUsers {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": store.ErrUserLimit.Error()})
			return
		}
	}
	if !s.regLimiter.allowCreate(ip, now) {
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "当前网络注册次数过多，请稍后再试"})
		return
	}
	email := local + "@" + domain
	status := "active"
	if settings.RequireApproval {
		status = "pending"
	}
	if err := s.db.RegisterUserWithInvite(ctx, email, body.Password, status, body.InviteCode); err != nil {
		switch {
		case errors.Is(err, store.ErrInviteInvalid), errors.Is(err, store.ErrInviteExhausted), errors.Is(err, store.ErrUserLimit):
			writeJSON(w, http.StatusForbidden, map[string]string{"error": err.Error()})
		case errors.Is(err, store.ErrEmailExists):
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		default:
			writeErr(w, http.StatusInternalServerError, err)
		}
		return
	}
	s.regLimiter.addCreate(ip, now)
	s.provisionMailbox(ctx, email)

	if status == "pending" {
		writeJSON(w, http.StatusOK, map[string]any{
			"ok": true, "email": email, "status": status, "logged_in": false,
			"message": "注册成功，请等待管理员审核通过后登录",
		})
		return
	}
	token, err := s.sess.createSession(ctx, email)
	if err != nil {
		logSessionError("create", err)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok": true, "email": email, "status": status, "logged_in": false,
			"message": "注册成功，但暂时无法自动登录，请稍后手动登录",
		})
		return
	}
	secure := isSecureRequest(r)
	http.SetCookie(w, &http.Cookie{
		Name: "session", Value: token, Path: "/", HttpOnly: true,
		Secure: secure, SameSite: http.SameSiteLaxMode, MaxAge: 7 * 24 * 3600,
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "email": email, "status": status, "logged_in": true, "is_admin": false,
	})
}

func (s *Server) switchMailbox(w http.ResponseWriter, r *http.Request) {
	e, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	if !e.isAdmin {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "仅管理员可以切换邮箱"})
		return
	}
	var body struct {
		Email string `json:"email"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&body) != nil || strings.TrimSpace(body.Email) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请选择要切换的邮箱"})
		return
	}
	target := strings.ToLower(strings.TrimSpace(body.Email))
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	token := s.cookieToken(r)
	if token == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "当前会话不支持切换邮箱"})
		return
	}
	ok, err := s.sess.setSessionMailbox(ctx, token, target)
	switch {
	case errors.Is(err, store.ErrSessionNotAdmin):
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "仅管理员可以切换邮箱"})
	case errors.Is(err, store.ErrSessionMailboxUnavailable):
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "目标邮箱不存在或不可用"})
	case err != nil:
		writeSessionUnavailable(w, "update", err)
	case !ok:
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "请先登录"})
	default:
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "email": target})
	}
}

func (s *Server) listMailboxes(w http.ResponseWriter, r *http.Request) {
	e, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	if !e.isAdmin {
		writeJSON(w, http.StatusOK, map[string]any{"mailboxes": []string{e.email}, "current": e.email})
		return
	}
	list, err := s.db.ListActiveUsers(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"mailboxes": list, "current": e.email})
}
