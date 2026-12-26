package webapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/z1HwanG/MailGo/internal/notify"
)

type notifyChannelsResponse struct {
	notify.Config
	OK       *bool           `json:"ok,omitempty"`
	Channels []notify.Config `json:"channels"`
}

func (s *Server) loadNotifyResponse(ctx context.Context) (notifyChannelsResponse, error) {
	channels, err := notify.LoadChannels(ctx, s.db)
	if err != nil {
		return notifyChannelsResponse{}, err
	}
	legacy, err := notify.LoadConfig(ctx, s.db)
	if err != nil {
		return notifyChannelsResponse{}, err
	}
	return notifyChannelsResponse{Config: legacy, Channels: channels}, nil
}

func (s *Server) writeNotifyResponse(ctx context.Context, w http.ResponseWriter, ok bool) {
	resp, err := s.loadNotifyResponse(ctx)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if ok {
		v := true
		resp.OK = &v
	}
	writeJSON(w, http.StatusOK, resp)
}

func validateChannelConfig(cfg *notify.Config) error {
	if cfg.Provider == "" {
		cfg.Provider = notify.ProviderBark
	}
	if !notify.IsSupportedProvider(cfg.Provider) {
		return errUnsupportedNotifyProvider
	}
	if cfg.Enabled {
		return notify.ValidateConfig(*cfg)
	}
	return nil
}

var errUnsupportedNotifyProvider = errors.New("不支持的通知渠道")

func (s *Server) adminGetNotify(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	resp, err := s.loadNotifyResponse(ctx)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) adminPutNotify(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 64<<10))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求读取失败"})
		return
	}
	var probe struct {
		Channels *[]notify.Config `json:"channels"`
	}
	if json.Unmarshal(raw, &probe) != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式错误"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	if probe.Channels != nil {
		channels := *probe.Channels
		if len(channels) == 0 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "通知渠道列表不能为空"})
			return
		}
		seen := make(map[string]bool, len(channels))
		for i := range channels {
			if err := validateChannelConfig(&channels[i]); err != nil {
				writeErr(w, http.StatusBadRequest, err)
				return
			}
			if seen[channels[i].Provider] {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "重复的通知渠道: " + channels[i].Provider})
				return
			}
			seen[channels[i].Provider] = true
		}
		if err := notify.SaveChannelsConfig(ctx, s.db, channels); err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
		s.writeNotifyResponse(ctx, w, true)
		return
	}
	var cfg notify.Config
	if json.Unmarshal(raw, &cfg) != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式错误"})
		return
	}
	if err := validateChannelConfig(&cfg); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err := notify.SaveChannelConfig(ctx, s.db, cfg); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	s.writeNotifyResponse(ctx, w, true)
}

func (s *Server) adminDeleteNotify(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Provider string `json:"provider"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&body) != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式错误"})
		return
	}
	if !notify.IsSupportedProvider(body.Provider) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": errUnsupportedNotifyProvider.Error()})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	if err := notify.ClearConfig(ctx, s.db, body.Provider); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	s.writeNotifyResponse(ctx, w, true)
}

func (s *Server) adminTestNotify(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 32<<10))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求读取失败"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	if len(bytes.TrimSpace(raw)) > 0 {
		var body struct {
			notify.Config
			Channel *notify.Config `json:"channel"`
		}
		if json.Unmarshal(raw, &body) != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式错误"})
			return
		}
		cfg := body.Config
		if body.Channel != nil {
			cfg = *body.Channel
		}
		if cfg.Provider == "" {
			cfg.Provider = notify.ProviderBark
		}
		if !notify.IsSupportedProvider(cfg.Provider) {
			writeErr(w, http.StatusBadRequest, errUnsupportedNotifyProvider)
			return
		}
		if err := notify.ValidateConfig(cfg); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		if err := s.notifier.SendTest(ctx, cfg); err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": "发送测试通知失败: " + err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}

	channels, loadErr := notify.LoadChannels(ctx, s.db)
	if loadErr != nil {
		writeErr(w, http.StatusInternalServerError, loadErr)
		return
	}
	var errs []string
	sent := 0
	for _, cfg := range channels {
		if !cfg.Enabled {
			continue
		}
		if err := s.notifier.SendTest(ctx, cfg); err != nil {
			errs = append(errs, cfg.Provider+": "+err.Error())
		}
		sent++
	}
	if sent == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "没有已启用的通知渠道"})
		return
	}
	if len(errs) > 0 {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "部分测试通知发送失败: " + strings.Join(errs, "; ")})
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
