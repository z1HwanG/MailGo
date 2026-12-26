package webapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/z1HwanG/MailGo/internal/dkim"
	"github.com/z1HwanG/MailGo/internal/store"
)

var dkimSelectorRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,30}[a-z0-9])?$`)

func (s *Server) adminGetRegistration(w http.ResponseWriter, r *http.Request) {
	settings, err := s.registrationSettings(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled": settings.Enabled, "invite_code": settings.InviteCode,
		"approval_required": settings.RequireApproval, "max_users": settings.MaxUsers,
	})
}

func (s *Server) adminPutRegistration(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Enabled          bool   `json:"enabled"`
		InviteCode       string `json:"invite_code"`
		ApprovalRequired bool   `json:"approval_required"`
		MaxUsers         int    `json:"max_users"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 32<<10)).Decode(&body) != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式错误"})
		return
	}
	invite := strings.TrimSpace(body.InviteCode)
	if len(invite) > 64 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "邀请码长度不能超过 64 位"})
		return
	}
	if body.MaxUsers < 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "用户上限不能为负数"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	err := s.db.SetSettings(ctx, map[string]string{
		store.SettingRegistrationEnabled:  strconv.FormatBool(body.Enabled),
		store.SettingRegistrationInvite:   invite,
		store.SettingRegistrationApproval: strconv.FormatBool(body.ApprovalRequired),
		store.SettingRegistrationMaxUsers: strconv.Itoa(body.MaxUsers),
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) adminUpdateDomain(w http.ResponseWriter, r *http.Request) {
	domain := strings.ToLower(strings.TrimSpace(r.PathValue("domain")))
	var body struct {
		RegistrationEnabled *bool `json:"registration_enabled"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&body) != nil || body.RegistrationEnabled == nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式错误"})
		return
	}
	if err := s.db.SetDomainRegistration(r.Context(), domain, *body.RegistrationEnabled); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) adminGenerateDKIM(w http.ResponseWriter, r *http.Request) {
	domain := strings.ToLower(strings.TrimSpace(r.PathValue("domain")))
	var body struct {
		Selector string `json:"selector"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&body)
	selector := strings.ToLower(strings.TrimSpace(body.Selector))
	if selector == "" {
		selector = "mailgo"
	}
	if !dkimSelectorRe.MatchString(selector) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "selector 仅支持小写字母、数字和连字符"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	if _, _, err := s.db.GetDomainDKIM(ctx, domain); err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "域名不存在"})
		return
	}
	pemText, _, err := dkim.GenerateKey(2048)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	txt, err := dkim.PublicKeyFromPEM(pemText)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if err := s.db.SetDomainDKIM(ctx, domain, selector, pemText); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if s.dkim != nil {
		s.dkim.Invalidate(domain)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "domain": domain, "selector": selector,
		"host": selector + "._domainkey", "value": txt,
		"note": "请尽快将 TXT 记录更新到 DNS；已发出的邮件不受影响，但队列中尚未投递的邮件仍带旧签名，轮换后可能校验失败",
	})
}
