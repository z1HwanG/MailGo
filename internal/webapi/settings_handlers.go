package webapi

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/z1HwanG/MailGo/internal/backup"
)

const maxBackupIntervalSeconds = int64(10 * 365 * 24 * time.Hour / time.Second)

func (s *Server) backupSchedule(ctx context.Context) (backup.Schedule, error) {
	values, err := s.db.GetSettings(ctx)
	if err != nil {
		return backup.Schedule{}, err
	}
	fallback := backup.Schedule{Interval: s.cfg.BackupInterval, Keep: s.cfg.BackupKeep}
	return backup.ScheduleFromSettings(values, fallback), nil
}

func (s *Server) backupSchedulePayload(schedule backup.Schedule) map[string]any {
	return map[string]any{
		"interval_seconds": int64(schedule.Interval / time.Second),
		"interval":         schedule.Interval.String(),
		"keep":             schedule.Keep,
		"encryption_mode":  s.backupEncryptionMode(),
	}
}

// backupEncryptionMode reports how new backups are created. It follows the backup
// service so the admin console and the creation path always agree, and it never
// exposes key material.
func (s *Server) backupEncryptionMode() string {
	if s.backups != nil {
		return s.backups.EncryptionMode()
	}
	return backup.EncryptionMode(s.cfg.BackupEncryptionKey, s.cfg.BackupAllowPlaintext)
}

func (s *Server) adminGetBackupSettings(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	schedule, err := s.backupSchedule(ctx)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, s.backupSchedulePayload(schedule))
}

func (s *Server) adminPutBackupSettings(w http.ResponseWriter, r *http.Request) {
	var body struct {
		IntervalSeconds *int64 `json:"interval_seconds"`
		Keep            *int   `json:"keep"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&body) != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式错误"})
		return
	}
	if body.IntervalSeconds == nil || body.Keep == nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "自动备份间隔和保留份数均不能为空"})
		return
	}
	if *body.IntervalSeconds < 0 || *body.IntervalSeconds > maxBackupIntervalSeconds {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "自动备份间隔需在 0 到 10 年之间"})
		return
	}
	if *body.Keep < 0 || *body.Keep > 100000 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "备份保留份数需在 0-100000 之间"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	schedule := backup.Schedule{
		Interval: time.Duration(*body.IntervalSeconds) * time.Second,
		Keep:     *body.Keep,
	}
	if err := s.db.SetSettings(ctx, map[string]string{
		backup.SettingInterval: schedule.Interval.String(),
		backup.SettingKeep:     strconv.Itoa(schedule.Keep),
	}); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if s.backups != nil {
		s.backups.NotifyScheduleChanged()
	}
	writeJSON(w, http.StatusOK, s.backupSchedulePayload(schedule))
}

const inviteCodeAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

func generateInviteCode() (string, error) {
	raw := make([]byte, 12)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	for i := range raw {
		raw[i] = inviteCodeAlphabet[int(raw[i])%len(inviteCodeAlphabet)]
	}
	return string(raw), nil
}

func (s *Server) adminGenerateInvite(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Uses int `json:"uses"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&body) != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式错误"})
		return
	}
	if body.Uses < 0 || body.Uses > 100000 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "邀请码份数需在 0-100000 之间"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	code, err := s.db.ReplaceInvitationCode(ctx, body.Uses, generateInviteCode)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "invite_code": code, "invite_limit": body.Uses,
		"invite_used": 0, "invite_remaining": inviteRemaining(body.Uses, 0),
	})
}
