package outbound

import (
	"context"
	"io"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/z1HwanG/MailGo/internal/config"
	"github.com/z1HwanG/MailGo/internal/maildir"
	"github.com/z1HwanG/MailGo/internal/store"
)

func TestNormalizeAddress(t *testing.T) {
	cases := map[string]string{
		"Alice <Alice@Example.com>":         "alice@example.com",
		`"ryan wong" <z1hwang@foxmail.com>`: "z1hwang@foxmail.com",
		"<mail@z1.cn.eu.org>":               "mail@z1.cn.eu.org",
		" bob@example.net ":                 "bob@example.net",
	}
	for in, want := range cases {
		got, err := normalizeAddress(in)
		if err != nil || got != want {
			t.Errorf("normalizeAddress(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "not-an-address", "a b@example.com"} {
		if _, err := normalizeAddress(bad); err == nil {
			t.Errorf("normalizeAddress(%q) should fail", bad)
		}
	}
}

func TestRemainingRecipientsSkipsDeliveredAndPermFailed(t *testing.T) {
	all := []string{"a@example.com", "b@example.com", "c@example.com", "a@example.com"}
	delivered := map[string]bool{"a@example.com": true}
	perm := map[string]string{"b@example.com": "550 mailbox unavailable"}
	got := remainingRecipients(all, delivered, perm)
	want := []string{"c@example.com"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("remainingRecipients = %v, want %v", got, want)
	}
}

func TestRemainingRecipientsKeepsFailedLocalRecipient(t *testing.T) {
	all := []string{"local@example.com", "remote@example.net"}
	delivered := map[string]bool{"remote@example.net": true}
	got := remainingRecipients(all, delivered, map[string]string{})
	want := []string{"local@example.com"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("remainingRecipients = %v, want %v", got, want)
	}
}

func TestQueueResultOutcomes(t *testing.T) {
	cases := []struct {
		name         string
		item         store.QueueItem
		attempts     int
		remaining    []string
		delivered    map[string]bool
		permFailed   map[string]string
		wantDone     bool
		wantRetry    int
		wantOutcome  string
		wantDelivery bool
		wantPermFail bool
	}{
		{
			name: "all delivered", attempts: 1,
			delivered: map[string]bool{"a@example.com": true}, permFailed: map[string]string{},
			wantDone: true, wantOutcome: "delivered", wantDelivery: true,
		},
		{
			name: "all permanently rejected", attempts: 1,
			delivered: map[string]bool{}, permFailed: map[string]string{"a@example.com": "550 mailbox unavailable"},
			wantDone: true, wantOutcome: "failed", wantPermFail: true,
		},
		{
			name: "mixed delivery and permanent rejection", attempts: 1,
			delivered:  map[string]bool{"a@example.com": true},
			permFailed: map[string]string{"b@example.com": "550 mailbox unavailable"},
			wantDone:   true, wantOutcome: "partial", wantDelivery: true, wantPermFail: true,
		},
		{
			name: "temporary failure retries", attempts: 1,
			remaining: []string{"local@example.com"}, delivered: map[string]bool{"remote@example.net": true},
			permFailed: map[string]string{}, wantRetry: 60, wantOutcome: "retrying", wantDelivery: true,
		},
		{
			name: "max attempts without delivery", item: store.QueueItem{Attempts: 9}, attempts: 10,
			remaining: []string{"retry@example.com"}, delivered: map[string]bool{}, permFailed: map[string]string{},
			wantDone: true, wantOutcome: "failed",
		},
		{
			name: "max attempts after earlier delivery", item: store.QueueItem{Attempts: 9, HadDelivery: true}, attempts: 10,
			remaining: []string{"retry@example.com"}, delivered: map[string]bool{}, permFailed: map[string]string{},
			wantDone: true, wantOutcome: "partial", wantDelivery: true,
		},
		{
			name: "partial remains partial after retry succeeds",
			item: store.QueueItem{HadDelivery: true, HadPermanentFailure: true, Outcome: "retrying"}, attempts: 1,
			delivered: map[string]bool{"retry@example.com": true}, permFailed: map[string]string{},
			wantDone: true, wantOutcome: "partial", wantDelivery: true, wantPermFail: true,
		},
		{
			name: "legacy partial is preserved", item: store.QueueItem{Outcome: "partial"}, attempts: 1,
			delivered: map[string]bool{}, permFailed: map[string]string{},
			wantDone: true, wantOutcome: "partial", wantDelivery: true, wantPermFail: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := buildQueueResult(tc.item, tc.attempts, tc.remaining, tc.delivered, tc.permFailed, nil)
			if got.Done != tc.wantDone || got.RetrySecs != tc.wantRetry || got.Outcome != tc.wantOutcome ||
				got.HadDelivery != tc.wantDelivery || got.HadPermanentFailure != tc.wantPermFail {
				t.Fatalf("buildQueueResult() = %+v, want done=%v retry=%d outcome=%s delivery=%v permanent_failure=%v",
					got, tc.wantDone, tc.wantRetry, tc.wantOutcome, tc.wantDelivery, tc.wantPermFail)
			}
			cleanup := got.Done && len(got.Recipients) == 0
			wantCleanup := tc.wantDone && len(tc.remaining) == 0
			if cleanup != wantCleanup {
				t.Fatalf("cleanup = %v, want %v", cleanup, wantCleanup)
			}
		})
	}
}

func TestDispatchRefillsImmediatelyAfterCompletion(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var mu sync.Mutex
	claims := 0
	worker := &Worker{
		wake: make(chan struct{}, 1),
		claim: func(ctx context.Context, limit int) ([]store.QueueItem, error) {
			mu.Lock()
			defer mu.Unlock()
			if claims >= 2 {
				return nil, nil
			}
			claims++
			return []store.QueueItem{{ID: int64(claims)}}, nil
		},
	}
	jobs := make(chan store.QueueItem)
	done := make(chan struct{}, deliveryConcurrency)
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		worker.dispatch(ctx, jobs, done)
	}()
	defer func() {
		cancel()
		<-finished
	}()

	select {
	case first := <-jobs:
		if first.ID != 1 {
			t.Fatalf("first job ID = %d", first.ID)
		}
	case <-time.After(time.Second):
		t.Fatal("initial job was not dispatched")
	}
	done <- struct{}{}
	select {
	case second := <-jobs:
		if second.ID != 2 {
			t.Fatalf("second job ID = %d", second.ID)
		}
	case <-time.After(time.Second):
		t.Fatal("idle worker did not receive the next job immediately")
	}
}

func TestDeliverLocalWritesMaildir(t *testing.T) {
	ms := &maildir.Store{Root: t.TempDir()}
	raw := []byte("From: bob@remote.test\r\nTo: alice@example.com\r\nSubject: local\r\n\r\nhello local\r\n")
	rel, size, err := ms.Deliver("alice@example.com", "INBOX", strings.NewReader(string(raw)))
	if err != nil || size == 0 {
		t.Fatalf("Deliver: rel=%s size=%d err=%v", rel, size, err)
	}
	rc, err := ms.Open("alice@example.com", rel)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer rc.Close()
	data, _ := io.ReadAll(rc)
	if !strings.Contains(string(data), "hello local") {
		t.Fatalf("unexpected content %q", data)
	}
}

func TestDeliveryLimitKeysDeduplicatesAndSortsDomains(t *testing.T) {
	worker := &Worker{}
	got := worker.deliveryLimitKeys([]string{
		"a@zeta.example", "b@alpha.example", "c@zeta.example",
	})
	want := []string{"alpha.example", "zeta.example"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("deliveryLimitKeys = %v, want %v", got, want)
	}
	worker.cfg = config.Config{RelayHost: "Relay.Example", RelayPort: 587}
	got = worker.deliveryLimitKeys([]string{"a@zeta.example", "b@alpha.example"})
	want = []string{"relay:relay.example:587"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("relay deliveryLimitKeys = %v, want %v", got, want)
	}
}
