package notify

import (
	"context"
	"testing"
	"time"
)

type noopSettingsStore struct{}

func (noopSettingsStore) GetSettings(context.Context) (map[string]string, error) {
	return map[string]string{}, nil
}

func (noopSettingsStore) SetSettings(context.Context, map[string]string) error { return nil }

func TestNotifySecurityAlertCooldown(t *testing.T) {
	n := &Notifier{db: noopSettingsStore{}}
	other := &Notifier{db: noopSettingsStore{}}
	securityAlertMu.Lock()
	securityAlertLast = map[string]time.Time{}
	securityAlertMu.Unlock()
	defer func() {
		securityAlertMu.Lock()
		securityAlertLast = map[string]time.Time{}
		securityAlertMu.Unlock()
	}()
	n.NotifySecurityAlert("send_rate_limit", "alice@example.com", 100)
	other.NotifySecurityAlert("send_rate_limit", "alice@example.com", 100)
	securityAlertMu.Lock()
	nKeys := len(securityAlertLast)
	securityAlertMu.Unlock()
	if nKeys != 1 {
		t.Fatalf("alert dedupe keys = %d, want 1 across notifier instances", nKeys)
	}
	n.NotifySecurityAlert("send_rate_limit", "bob@example.com", 100)
	securityAlertMu.Lock()
	nKeys = len(securityAlertLast)
	securityAlertMu.Unlock()
	if nKeys != 2 {
		t.Fatalf("alert dedupe keys = %d, want 2 for separate account", nKeys)
	}
}
