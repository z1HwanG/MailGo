package webapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/z1HwanG/MailGo/internal/notify"
)

func (s *Server) adminGetNotify(w http.ResponseWriter, r *http.Request) {
	cfg, err := notify.LoadConfig(r.Context(), s.db)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, cfg)
}

func (s *Server) adminPutNotify(w http.ResponseWriter, r *http.Request) {
	var cfg notify.Config
	if json.NewDecoder(io.LimitReader(r.Body, 32<<10)).Decode(&cfg) != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式错误"})
		return
	}
	if cfg.Provider == "" {
		cfg.Provider = notify.ProviderBark
	}
	switch cfg.Provider {
	case notify.ProviderBark, notify.ProviderFeishu, notify.ProviderTelegram, notify.ProviderWebhook:
	default:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "不支持的通知渠道"})
		return
	}
	if cfg.Enabled {
		if err := notify.ValidateConfig(cfg); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	if err := notify.SaveConfig(ctx, s.db, cfg); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) adminTestNotify(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	if err := s.notifier.SendTest(ctx); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "发送测试通知失败: " + err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
