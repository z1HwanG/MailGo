package notify

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSendOpsUsesOnlyEnabledChannelsAndCleanPayload(t *testing.T) {
	got := make(map[string]any)
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		_ = json.NewDecoder(r.Body).Decode(&got)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	disabledHits := 0
	disabledSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		disabledHits++
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer disabledSrv.Close()

	store := newMemorySettingsStore(map[string]string{
		channelEnabledKey(ProviderWebhook): "true",
		KeyWebhookURL:                      srv.URL,
		channelEnabledKey(ProviderBark):    "false",
		KeyBarkURL:                         disabledSrv.URL,
	})
	n := &Notifier{db: store, client: srv.Client()}
	dispatched, err := n.SendOps(context.Background(), "ops_alert", "MailGO operational alert: backup run", "The latest manual or scheduled backup run failed.")
	if err != nil || !dispatched {
		t.Fatalf("SendOps dispatched=%v err=%v", dispatched, err)
	}
	if hits != 1 || disabledHits != 0 {
		t.Fatalf("channel calls enabled=%d disabled=%d", hits, disabledHits)
	}
	if got["event"] != "ops_alert" || got["title"] != "MailGO operational alert: backup run" || got["text"] != "The latest manual or scheduled backup run failed." {
		t.Fatalf("unexpected ops payload: %+v", got)
	}
	off, err := (&Notifier{db: newMemorySettingsStore(nil), client: srv.Client()}).SendOps(context.Background(), "ops_alert", "t", "b")
	if err != nil || off || hits != 1 {
		t.Fatalf("all-disabled channels dispatched=%v err=%v hits=%d", off, err, hits)
	}
	for _, forbidden := range []string{"account", "mailbox", "from", "preview", "password", "token"} {
		if _, exists := got[forbidden]; exists {
			t.Fatalf("ops webhook payload contains sensitive/unexpected key %s", forbidden)
		}
	}
}

func TestSendOpsRequiresAtLeastOneChannelSuccess(t *testing.T) {
	okSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":200}`))
	}))
	defer okSrv.Close()
	failSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "raw provider secret failure", http.StatusInternalServerError)
	}))
	defer failSrv.Close()
	store := newMemorySettingsStore(map[string]string{
		channelEnabledKey(ProviderBark):    "true",
		channelEnabledKey(ProviderWebhook): "true",
		KeyBarkURL:                         okSrv.URL,
		KeyWebhookURL:                      failSrv.URL,
	})
	n := &Notifier{db: store, client: okSrv.Client()}

	ok, err := n.SendOps(context.Background(), "ops_alert", "t", "b")
	if !ok || err == nil {
		t.Fatalf("partial failure = ok %v err %v, want delivered true and non-nil error", ok, err)
	}
	store.values[KeyBarkURL] = failSrv.URL
	ok, err = n.SendOps(context.Background(), "ops_alert", "t", "b")
	if ok || err == nil {
		t.Fatalf("all failed = ok %v err %v, want delivered false and error", ok, err)
	}
	store.values[channelEnabledKey(ProviderBark)] = "false"
	store.values[channelEnabledKey(ProviderWebhook)] = "false"
	ok, err = n.SendOps(context.Background(), "ops_alert", "t", "b")
	if ok || err != nil {
		t.Fatalf("no enabled = ok %v err %v, want false/nil", ok, err)
	}
}
