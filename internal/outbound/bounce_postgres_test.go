package outbound

import (
	"bytes"
	"context"
	cryptorand "crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/z1HwanG/MailGo/internal/config"
	"github.com/z1HwanG/MailGo/internal/maildir"
	"github.com/z1HwanG/MailGo/internal/store"
)

func newIsolatedOutboundDB(t *testing.T, ctx context.Context, dsn string) *store.DB {
	t.Helper()
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("connect admin pool: %v", err)
	}
	if _, err := admin.Exec(ctx, `CREATE EXTENSION IF NOT EXISTS pg_trgm`); err != nil {
		admin.Close()
		t.Skipf("cannot ensure pg_trgm extension in public schema: %v", err)
	}
	var extensionSchema string
	if err := admin.QueryRow(ctx, `SELECT n.nspname FROM pg_extension e JOIN pg_namespace n ON n.oid = e.extnamespace WHERE e.extname = 'pg_trgm'`).Scan(&extensionSchema); err != nil || extensionSchema != "public" {
		admin.Close()
		t.Skipf("pg_trgm must be installed in public schema for isolated outbound test (schema=%q err=%v)", extensionSchema, err)
	}
	var suffix [6]byte
	if _, err := cryptorand.Read(suffix[:]); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	schema := "bout_" + hex.EncodeToString(suffix[:])
	quoted := pgx.Identifier{schema}.Sanitize()
	if _, err := admin.Exec(ctx, `CREATE SCHEMA `+quoted); err != nil {
		admin.Close()
		t.Fatalf("create schema: %v", err)
	}
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, _ = admin.Exec(cleanupCtx, `DROP SCHEMA IF EXISTS `+quoted+` CASCADE`)
		admin.Close()
	})
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("parse test DSN: %v", err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema + ",public"
	cfg.MaxConns = 4
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatalf("connect schema pool: %v", err)
	}
	t.Cleanup(pool.Close)
	db := &store.DB{Pool: pool}
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate isolated schema: %v", err)
	}
	return db
}

func addOutboundTestUser(t *testing.T, ctx context.Context, db *store.DB, email string) {
	t.Helper()
	if err := db.AddUser(ctx, email, "{{SECRET_5t6a7b8c9d}}", false); err != nil {
		t.Fatalf("add user %s: %v", email, err)
	}
}

func insertOutboundJob(t *testing.T, ctx context.Context, db *store.DB, sender string, recipients []string, spoolPath string, attempts int) int64 {
	t.Helper()
	var id int64
	err := db.Pool.QueryRow(ctx, `INSERT INTO outbound_queue
		(sender, recipients, original_recipients, spool_path, attempts, outcome)
		VALUES ($1,$2,$2,$3,$4,'pending') RETURNING id`,
		sender, recipients, spoolPath, attempts).Scan(&id)
	if err != nil {
		t.Fatalf("insert queue job: %v", err)
	}
	return id
}

func claimOutboundJob(t *testing.T, ctx context.Context, db *store.DB, id int64) store.QueueItem {
	t.Helper()
	_, _ = db.Pool.Exec(ctx, `UPDATE outbound_queue SET next_attempt_at=now() WHERE id=$1`, id)
	items, err := db.ClaimPendingExcluding(ctx, 20, nil)
	if err != nil {
		t.Fatalf("claim queue: %v", err)
	}
	for _, item := range items {
		if item.ID == id {
			return item
		}
	}
	t.Fatalf("queue job %d was not claimed (got %d items)", id, len(items))
	return store.QueueItem{}
}

func writeOutboundTestSpool(t *testing.T, raw string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "job.eml")
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

type bounceRowState struct {
	Status           string
	Outcome          string
	Failures         []store.RecipientFailure
	Subject          string
	MessageID        string
	BounceID         string
	RenderHost       string
	FileRelPath      string
	DeliveredRelPath string
	Exists           bool
}

func readBounceRow(t *testing.T, ctx context.Context, db *store.DB, queueID int64) bounceRowState {
	t.Helper()
	var state bounceRowState
	var raw []byte
	err := db.Pool.QueryRow(ctx, `SELECT status, outcome, failures, subject, message_id,
		bounce_id, render_host, file_relpath, delivered_relpath
		FROM outbound_bounces WHERE queue_id=$1`, queueID).
		Scan(&state.Status, &state.Outcome, &raw, &state.Subject, &state.MessageID,
			&state.BounceID, &state.RenderHost, &state.FileRelPath, &state.DeliveredRelPath)
	if errors.Is(err, pgx.ErrNoRows) {
		return state
	}
	if err != nil {
		t.Fatalf("read bounce row: %v", err)
	}
	state.Exists = true
	if err := json.Unmarshal(raw, &state.Failures); err != nil {
		t.Fatalf("decode bounce failures: %v", err)
	}
	return state
}

func countMessagesInFolder(t *testing.T, ctx context.Context, db *store.DB, owner, folder string) int {
	t.Helper()
	var n int
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM messages WHERE owner_email=$1 AND folder=$2`, owner, folder).Scan(&n); err != nil {
		t.Fatalf("count messages: %v", err)
	}
	return n
}

func countMaildirFiles(t *testing.T, root string) int {
	t.Helper()
	n := 0
	err := filepath.Walk(root, func(_ string, info os.FileInfo, err error) error {
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if !info.IsDir() {
			n++
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func bounceMessageContent(t *testing.T, ctx context.Context, db *store.DB, mailStore *maildir.Store, owner string) (relPath, content string) {
	t.Helper()
	if err := db.Pool.QueryRow(ctx, `SELECT relpath FROM messages WHERE owner_email=$1 AND folder='INBOX' ORDER BY id DESC LIMIT 1`, owner).Scan(&relPath); err != nil {
		t.Fatalf("read bounce relpath: %v", err)
	}
	rc, err := mailStore.Open(owner, relPath)
	if err != nil {
		t.Fatalf("open bounce maildir file: %v", err)
	}
	data, err := io.ReadAll(rc)
	_ = rc.Close()
	if err != nil {
		t.Fatalf("read bounce maildir file: %v", err)
	}
	return relPath, string(data)
}

func TestOutboundBouncePostgres(t *testing.T) {
	dsn := os.Getenv("MAILGO_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set MAILGO_TEST_DATABASE_URL to a disposable PostgreSQL database to run this test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	db := newIsolatedOutboundDB(t, ctx, dsn)
	mailStore := &maildir.Store{Root: t.TempDir()}
	worker := &Worker{cfg: config.Config{Hostname: "mail.bounce.test"}, db: db, mail: mailStore}
	sender := "sender@example.com"
	addOutboundTestUser(t, ctx, db, sender)

	t.Run("5xx permanent failure creates one DSN once", func(t *testing.T) {
		spool := writeOutboundTestSpool(t, "Subject: Original Subject\r\nMessage-ID: <orig-5xx@example.net>\r\n\r\nBODY-SECRET\r\n")
		jobID := insertOutboundJob(t, ctx, db, sender, []string{"bad@example.net"}, spool, 0)
		item := claimOutboundJob(t, ctx, db, jobID)
		err := db.UpdateQueueResult(ctx, jobID, item.ClaimToken, store.QueueResult{
			Recipients: []string{}, Attempts: 1,
			LastError: "bad@example.net: SMTP error 550: no such user",
			Done:      true, Outcome: "failed", HadPermanentFailure: true,
			AttemptFailures: []store.RecipientFailure{{Recipient: "bad@example.net", Reason: "SMTP error 550: no such user", Permanent: true}},
			OriginalSubject: "Original Subject", OriginalMessageID: "<orig-5xx@example.net>",
		})
		if err != nil {
			t.Fatalf("terminal update: %v", err)
		}
		row := readBounceRow(t, ctx, db, jobID)
		if !row.Exists || row.Status != "pending" || len(row.Failures) != 1 || !row.Failures[0].Permanent {
			t.Fatalf("bounce row = %+v", row)
		}
		worker.processPendingBounces(ctx)
		if got := countMessagesInFolder(t, ctx, db, sender, "INBOX"); got != 1 {
			t.Fatalf("INBOX messages = %d, want 1", got)
		}
		row = readBounceRow(t, ctx, db, jobID)
		if row.Status != "delivered" {
			t.Fatalf("bounce status = %q, want delivered", row.Status)
		}
		_, content := bounceMessageContent(t, ctx, db, mailStore, sender)
		for _, want := range []string{"multipart/report", "report-type=delivery-status", "Auto-Submitted: auto-replied", "X-Auto-Response-Suppress: All", "Final-Recipient: rfc822; bad@example.net", "Status: 5.0.0", "Action: failed", "Original Subject", "<orig-5xx@example.net>"} {
			if !strings.Contains(content, want) {
				t.Fatalf("bounce missing %q:\n%s", want, content)
			}
		}
		if strings.Contains(content, "BODY-SECRET") || !strings.Contains(content, "550: no such user") {
			t.Fatalf("bounce content boundary violation:\n%s", content)
		}
		var queueCount, messageCount int
		if err := db.Pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM outbound_queue), (SELECT count(*) FROM messages)`).Scan(&queueCount, &messageCount); err != nil {
			t.Fatal(err)
		}
		if queueCount != 1 || messageCount != 1 {
			t.Fatalf("queue=%d messages=%d, want original job + one local bounce only", queueCount, messageCount)
		}
		worker.processPendingBounces(ctx)
		if got := countMessagesInFolder(t, ctx, db, sender, "INBOX"); got != 1 {
			t.Fatalf("duplicate bounce delivered: INBOX=%d", got)
		}
	})

	t.Run("4xx retry then success produces no bounce", func(t *testing.T) {
		spool := writeOutboundTestSpool(t, "Subject: retry\r\nMessage-ID: <retry@example.net>\r\n\r\nbody\r\n")
		jobID := insertOutboundJob(t, ctx, db, sender, []string{"later@example.net"}, spool, 0)
		item := claimOutboundJob(t, ctx, db, jobID)
		if err := db.UpdateQueueResult(ctx, jobID, item.ClaimToken, store.QueueResult{
			Recipients: []string{"later@example.net"}, Attempts: 1,
			LastError: "later@example.net: SMTP error 450: try later",
			Done:      false, RetrySecs: 60, Outcome: "retrying",
			AttemptFailures: []store.RecipientFailure{{Recipient: "later@example.net", Reason: "SMTP error 450: try later"}},
		}); err != nil {
			t.Fatalf("retrying update: %v", err)
		}
		row := readBounceRow(t, ctx, db, jobID)
		if !row.Exists || row.Status != "open" || len(row.Failures) != 1 {
			t.Fatalf("open bounce row = %+v", row)
		}
		item = claimOutboundJob(t, ctx, db, jobID)
		if err := db.UpdateQueueResult(ctx, jobID, item.ClaimToken, store.QueueResult{
			Recipients: []string{}, Attempts: 2, Done: true, Outcome: "delivered", HadDelivery: true,
			DeliveredRecipients: []string{"later@example.net"},
		}); err != nil {
			t.Fatalf("delivered update: %v", err)
		}
		if row := readBounceRow(t, ctx, db, jobID); row.Exists {
			t.Fatalf("successful retry left bounce row: %+v", row)
		}
		before := countMessagesInFolder(t, ctx, db, sender, "INBOX")
		worker.processPendingBounces(ctx)
		if after := countMessagesInFolder(t, ctx, db, sender, "INBOX"); after != before {
			t.Fatalf("4xx success sent bounce: before=%d after=%d", before, after)
		}
	})

	t.Run("4xx exhausted retries produce one bounce", func(t *testing.T) {
		spool := writeOutboundTestSpool(t, "Subject: exhausted\r\n\r\nbody\r\n")
		jobID := insertOutboundJob(t, ctx, db, sender, []string{"busy@example.net"}, spool, 9)
		item := claimOutboundJob(t, ctx, db, jobID)
		if err := db.UpdateQueueResult(ctx, jobID, item.ClaimToken, store.QueueResult{
			Recipients: []string{"busy@example.net"}, Attempts: 10,
			LastError: "busy@example.net: SMTP error 451: still busy",
			Done:      true, Outcome: "failed",
			AttemptFailures: []store.RecipientFailure{{Recipient: "busy@example.net", Reason: "SMTP error 451: still busy"}},
		}); err != nil {
			t.Fatalf("exhausted update: %v", err)
		}
		row := readBounceRow(t, ctx, db, jobID)
		if !row.Exists || row.Status != "pending" || row.Failures[0].Permanent {
			t.Fatalf("exhausted bounce row = %+v", row)
		}
		worker.processPendingBounces(ctx)
		_, content := bounceMessageContent(t, ctx, db, mailStore, sender)
		if !strings.Contains(content, "Status: 4.4.0") || !strings.Contains(content, "busy@example.net") || !strings.Contains(content, "451: still busy") {
			t.Fatalf("exhausted bounce content:\n%s", content)
		}
	})

	t.Run("mixed multi-round partial lists only accumulated failed recipients", func(t *testing.T) {
		spool := writeOutboundTestSpool(t, "Subject: mixed\r\nMessage-ID: <mixed@example.net>\r\n\r\nbody\r\n")
		rcpts := []string{"a-perm@example.net", "b-temp@example.net", "c-perm@example.net", "d-ok@example.net"}
		jobID := insertOutboundJob(t, ctx, db, sender, rcpts, spool, 0)
		item := claimOutboundJob(t, ctx, db, jobID)
		if err := db.UpdateQueueResult(ctx, jobID, item.ClaimToken, store.QueueResult{
			Recipients: []string{"b-temp@example.net", "c-perm@example.net"}, Attempts: 1,
			LastError: "a-perm@example.net: 550 no user; c-perm@example.net: 451 later",
			Done:      false, RetrySecs: 60, Outcome: "retrying", HadDelivery: true, HadPermanentFailure: true,
			DeliveredRecipients: []string{"d-ok@example.net"},
			AttemptFailures: []store.RecipientFailure{
				{Recipient: "a-perm@example.net", Reason: "550 no user", Permanent: true},
				{Recipient: "b-temp@example.net", Reason: "450 try later"},
				{Recipient: "c-perm@example.net", Reason: "451 later"},
			},
		}); err != nil {
			t.Fatalf("round 1: %v", err)
		}
		item = claimOutboundJob(t, ctx, db, jobID)
		if err := db.UpdateQueueResult(ctx, jobID, item.ClaimToken, store.QueueResult{
			Recipients: []string{"b-temp@example.net"}, Attempts: 2,
			LastError: "b-temp@example.net: 450 still later",
			Done:      false, RetrySecs: 60, Outcome: "retrying", HadDelivery: true, HadPermanentFailure: true,
			AttemptFailures: []store.RecipientFailure{
				{Recipient: "b-temp@example.net", Reason: "450 still later"},
				{Recipient: "c-perm@example.net", Reason: "550 mailbox disabled", Permanent: true},
			},
		}); err != nil {
			t.Fatalf("round 2: %v", err)
		}
		item = claimOutboundJob(t, ctx, db, jobID)
		if err := db.UpdateQueueResult(ctx, jobID, item.ClaimToken, store.QueueResult{
			Recipients: []string{}, Attempts: 3, Done: true, Outcome: "partial",
			HadDelivery: true, HadPermanentFailure: true,
			DeliveredRecipients: []string{"b-temp@example.net"},
		}); err != nil {
			t.Fatalf("round 3: %v", err)
		}
		row := readBounceRow(t, ctx, db, jobID)
		if !row.Exists || row.Status != "pending" || row.Outcome != "partial" || len(row.Failures) != 2 {
			t.Fatalf("partial bounce row = %+v", row)
		}
		if row.Failures[0].Recipient != "a-perm@example.net" || row.Failures[1].Recipient != "c-perm@example.net" {
			t.Fatalf("accumulated failures = %+v, want only a-perm and c-perm", row.Failures)
		}
		if row.Failures[1].Reason != "550 mailbox disabled" {
			t.Fatalf("updated reason = %q", row.Failures[1].Reason)
		}
		worker.processPendingBounces(ctx)
		_, content := bounceMessageContent(t, ctx, db, mailStore, sender)
		for _, want := range []string{"Some recipients received the message", "a-perm@example.net", "c-perm@example.net", "Status: 5.0.0"} {
			if !strings.Contains(content, want) {
				t.Fatalf("partial bounce missing %q:\n%s", want, content)
			}
		}
		for _, absent := range []string{"b-temp@example.net", "d-ok@example.net"} {
			if strings.Contains(content, absent) {
				t.Fatalf("partial bounce leaked non-failed recipient %s:\n%s", absent, content)
			}
		}
	})

	t.Run("lost lease never creates or sends bounce and rollback preserves queue", func(t *testing.T) {
		spool := writeOutboundTestSpool(t, "Subject: claim\r\n\r\nbody\r\n")
		jobID := insertOutboundJob(t, ctx, db, sender, []string{"claim@example.net"}, spool, 0)
		item1 := claimOutboundJob(t, ctx, db, jobID)
		terminal := store.QueueResult{
			Recipients: []string{"claim@example.net"}, Attempts: 10, Done: true, Outcome: "failed",
			AttemptFailures: []store.RecipientFailure{{Recipient: "claim@example.net", Reason: "450 exhausted"}},
		}
		if err := db.UpdateQueueResult(ctx, jobID, "stale-token", terminal); err == nil || !strings.Contains(err.Error(), "claim lost") {
			t.Fatalf("stale token update error = %v", err)
		}
		if row := readBounceRow(t, ctx, db, jobID); row.Exists {
			t.Fatalf("lost lease created bounce row: %+v", row)
		}
		if _, err := db.Pool.Exec(ctx, `UPDATE outbound_queue SET claimed_until=now()-interval '1 second' WHERE id=$1`, jobID); err != nil {
			t.Fatal(err)
		}
		item2 := claimOutboundJob(t, ctx, db, jobID)
		if item2.ClaimToken == item1.ClaimToken {
			t.Fatal("claim token did not change")
		}
		if err := db.UpdateQueueResult(ctx, jobID, item1.ClaimToken, terminal); err == nil {
			t.Fatal("expired lease update succeeded")
		}
		if row := readBounceRow(t, ctx, db, jobID); row.Exists {
			t.Fatalf("expired lease created bounce row: %+v", row)
		}
		// Force the bounce JSONB write to fail with a trigger; the queue result must roll back too.
		if _, err := db.Pool.Exec(ctx, `CREATE OR REPLACE FUNCTION fail_bounce_insert() RETURNS trigger AS $$
			BEGIN
				IF NEW.subject = 'force-rollback' THEN
					RAISE EXCEPTION 'forced bounce failure';
				END IF;
				RETURN NEW;
			END;
			$$ LANGUAGE plpgsql`); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Pool.Exec(ctx, `CREATE TRIGGER fail_bounce_insert BEFORE INSERT OR UPDATE ON outbound_bounces
			FOR EACH ROW EXECUTE FUNCTION fail_bounce_insert()`); err != nil {
			t.Fatal(err)
		}
		bad := terminal
		bad.OriginalSubject = "force-rollback"
		if err := db.UpdateQueueResult(ctx, jobID, item2.ClaimToken, bad); err == nil {
			t.Fatal("forced bounce failure should fail transaction")
		}
		if _, err := db.Pool.Exec(ctx, `DROP TRIGGER fail_bounce_insert ON outbound_bounces`); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Pool.Exec(ctx, `DROP FUNCTION fail_bounce_insert()`); err != nil {
			t.Fatal(err)
		}
		var done bool
		var attempts int
		var token string
		if err := db.Pool.QueryRow(ctx, `SELECT done, attempts, claim_token FROM outbound_queue WHERE id=$1`, jobID).Scan(&done, &attempts, &token); err != nil {
			t.Fatal(err)
		}
		if done || attempts != 0 || token != item2.ClaimToken {
			t.Fatalf("failed transaction changed queue: done=%v attempts=%d token=%q want token %q", done, attempts, token, item2.ClaimToken)
		}
		if row := readBounceRow(t, ctx, db, jobID); row.Exists {
			t.Fatalf("failed transaction left bounce row: %+v", row)
		}
		if err := db.UpdateQueueResult(ctx, jobID, item2.ClaimToken, terminal); err != nil {
			t.Fatalf("valid update after rollback: %v", err)
		}
		if row := readBounceRow(t, ctx, db, jobID); !row.Exists || row.Status != "pending" {
			t.Fatalf("bounce after valid update = %+v", row)
		}
		// A pending bounce is cancelled as a suppressed tombstone when an administrator retries.
		if err := db.RetryQueueItem(ctx, jobID); err != nil {
			t.Fatalf("retry pending job: %v", err)
		}
		if row := readBounceRow(t, ctx, db, jobID); !row.Exists || row.Status != "suppressed" {
			t.Fatalf("pending bounce after manual retry = %+v, want suppressed tombstone", row)
		}
		worker.processPendingBounces(ctx)
	})

	t.Run("restart, write failure retry, manual retry, user delete, drafts, no loop/external", func(t *testing.T) {
		draftRel, draftSize, err := mailStore.Deliver(sender, "Drafts", strings.NewReader("Subject: my draft\r\n\r\nDRAFT-SECRET"))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.InsertMessageAt(ctx, sender, "Drafts", draftRel, []string{}, draftSize); err != nil {
			t.Fatal(err)
		}
		spool := writeOutboundTestSpool(t, "Subject: retry write\r\nMessage-ID: <retry-write@example.net>\r\n\r\nbody\r\n")
		jobID := insertOutboundJob(t, ctx, db, sender, []string{"fail@example.net"}, spool, 9)
		item := claimOutboundJob(t, ctx, db, jobID)
		if err := db.UpdateQueueResult(ctx, jobID, item.ClaimToken, store.QueueResult{
			Recipients: []string{"fail@example.net"}, Attempts: 10,
			LastError: "fail@example.net: 550 no user", Done: true, Outcome: "failed",
			AttemptFailures: []store.RecipientFailure{{Recipient: "fail@example.net", Reason: "550 no user", Permanent: true}},
			OriginalSubject: "retry write", OriginalMessageID: "<retry-write@example.net>",
		}); err != nil {
			t.Fatal(err)
		}
		beforeInbox := countMessagesInFolder(t, ctx, db, sender, "INBOX")
		beforeFiles := countMaildirFiles(t, mailStore.Root)
		failOnce := true
		worker.completeBounce = func(callCtx context.Context, queueID int64, claimToken, owner, from, subject, relpath string, size int64) error {
			if failOnce {
				failOnce = false
				return errors.New("index write failed")
			}
			return db.CompleteBounceDelivery(callCtx, queueID, claimToken, owner, from, subject, relpath, size)
		}
		worker.processPendingBounces(ctx)
		if got := countMessagesInFolder(t, ctx, db, sender, "INBOX"); got != beforeInbox {
			t.Fatalf("failed index commit left message row: %d -> %d", beforeInbox, got)
		}
		if got := countMaildirFiles(t, mailStore.Root); got != beforeFiles+1 {
			t.Fatalf("failed index commit should retain deterministic file: %d -> %d", beforeFiles, got)
		}
		if row := readBounceRow(t, ctx, db, jobID); row.Status != "pending" {
			t.Fatalf("bounce after failed index = %+v", row)
		}
		if _, err := db.Pool.Exec(ctx, `UPDATE outbound_bounces SET claimed_until=now()-interval '1 second' WHERE queue_id=$1`, jobID); err != nil {
			t.Fatal(err)
		}
		// Simulate a restarted worker with a fresh Worker instance and a changed hostname;
		// delivery content must reuse the persisted render hostname and file identity.
		restarted := &Worker{cfg: config.Config{Hostname: "mail.changed.test"}, db: db, mail: mailStore}
		restarted.processPendingBounces(ctx)
		if got := countMessagesInFolder(t, ctx, db, sender, "INBOX"); got != beforeInbox+1 {
			t.Fatalf("restart bounce delivery INBOX=%d, want %d", got, beforeInbox+1)
		}
		if got := countMaildirFiles(t, mailStore.Root); got != beforeFiles+1 {
			t.Fatalf("restart created a duplicate bounce file: %d -> %d", beforeFiles, got)
		}
		_, content := bounceMessageContent(t, ctx, db, mailStore, sender)
		if !strings.Contains(content, "Auto-Submitted: auto-replied") || !strings.Contains(content, "fail@example.net") {
			t.Fatalf("restart bounce content missing markers:\n%s", content)
		}
		if !strings.Contains(content, "@mail.bounce.test>") || strings.Contains(content, "mail.changed.test") {
			t.Fatalf("restart did not reuse persisted render hostname:\n%s", content)
		}
		if got := countMessagesInFolder(t, ctx, db, sender, "Drafts"); got != 1 {
			t.Fatalf("draft affected by bounce delivery: %d", got)
		}
		if draft, err := os.ReadFile(filepath.Join(mailStore.Root, sender, filepath.FromSlash(draftRel))); err != nil || !strings.Contains(string(draft), "DRAFT-SECRET") {
			t.Fatalf("draft file changed: err=%v", err)
		}
		// A restarted worker must not redeliver a delivered bounce.
		restarted.processPendingBounces(ctx)
		if got := countMessagesInFolder(t, ctx, db, sender, "INBOX"); got != beforeInbox+1 {
			t.Fatalf("duplicate delivery after restart: %d", got)
		}
		// Manual retry resets the original job but never creates a second bounce.
		if err := db.RetryQueueItem(ctx, jobID); err != nil {
			t.Fatalf("manual retry: %v", err)
		}
		item = claimOutboundJob(t, ctx, db, jobID)
		if err := db.UpdateQueueResult(ctx, jobID, item.ClaimToken, store.QueueResult{
			Recipients: []string{"fail@example.net"}, Attempts: 10,
			LastError: "fail@example.net: 550 no user", Done: true, Outcome: "failed",
			AttemptFailures: []store.RecipientFailure{{Recipient: "fail@example.net", Reason: "550 no user", Permanent: true}},
		}); err != nil {
			t.Fatal(err)
		}
		restarted.processPendingBounces(ctx)
		if got := countMessagesInFolder(t, ctx, db, sender, "INBOX"); got != beforeInbox+1 {
			t.Fatalf("manual retry produced duplicate bounce: %d", got)
		}
		if row := readBounceRow(t, ctx, db, jobID); row.Status != "delivered" {
			t.Fatalf("bounce status after retry = %+v", row)
		}
		// User deletes the delivered bounce; later retries must not recreate a copy.
		var bounceRel string
		if err := db.Pool.QueryRow(ctx, `SELECT relpath FROM messages WHERE owner_email=$1 AND folder='INBOX' ORDER BY id DESC LIMIT 1`, sender).Scan(&bounceRel); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Pool.Exec(ctx, `DELETE FROM messages WHERE owner_email=$1 AND folder='INBOX'`, sender); err != nil {
			t.Fatal(err)
		}
		_ = os.Remove(filepath.Join(mailStore.Root, sender, filepath.FromSlash(bounceRel)))
		if err := db.RetryQueueItem(ctx, jobID); err != nil {
			t.Fatalf("second manual retry: %v", err)
		}
		item = claimOutboundJob(t, ctx, db, jobID)
		if err := db.UpdateQueueResult(ctx, jobID, item.ClaimToken, store.QueueResult{
			Recipients: []string{"fail@example.net"}, Attempts: 10, Done: true, Outcome: "failed",
			AttemptFailures: []store.RecipientFailure{{Recipient: "fail@example.net", Reason: "550 no user", Permanent: true}},
		}); err != nil {
			t.Fatal(err)
		}
		restarted.processPendingBounces(ctx)
		if got := countMessagesInFolder(t, ctx, db, sender, "INBOX"); got != 0 {
			t.Fatalf("user-deleted bounce was recreated: INBOX=%d", got)
		}
	})

	t.Run("suppression: empty, non-local, auto-generated, mailer-daemon", func(t *testing.T) {
		before := countMessagesInFolder(t, ctx, db, sender, "INBOX")
		cases := []struct {
			name   string
			sender string
			auto   bool
		}{
			{name: "empty envelope", sender: ""},
			{name: "angle empty", sender: "<>"},
			{name: "non-local", sender: "outside@remote.example"},
			{name: "auto-generated", sender: sender, auto: true},
			{name: "mailer-daemon", sender: "mailer-daemon@example.com"},
		}
		for _, tc := range cases {
			spool := writeOutboundTestSpool(t, "Subject: suppress\r\nAuto-Submitted: auto-replied\r\n\r\nbody\r\n")
			jobID := insertOutboundJob(t, ctx, db, tc.sender, []string{"bad@example.net"}, spool, 0)
			item := claimOutboundJob(t, ctx, db, jobID)
			if err := db.UpdateQueueResult(ctx, jobID, item.ClaimToken, store.QueueResult{
				Recipients: []string{}, Attempts: 1, Done: true, Outcome: "failed", HadPermanentFailure: true,
				AttemptFailures: []store.RecipientFailure{{Recipient: "bad@example.net", Reason: "550 no user", Permanent: true}},
				AutoGenerated:   tc.auto,
			}); err != nil {
				t.Fatalf("%s update: %v", tc.name, err)
			}
			row := readBounceRow(t, ctx, db, jobID)
			if row.Exists && row.Status != "suppressed" {
				t.Fatalf("%s bounce status = %+v, want suppressed", tc.name, row)
			}
		}
		var queueBefore int
		if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM outbound_queue`).Scan(&queueBefore); err != nil {
			t.Fatal(err)
		}
		worker.processPendingBounces(ctx)
		if got := countMessagesInFolder(t, ctx, db, sender, "INBOX"); got != before {
			t.Fatalf("suppressed bounce delivered: before=%d after=%d", before, got)
		}
		var queueCount int
		if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM outbound_queue`).Scan(&queueCount); err != nil {
			t.Fatal(err)
		}
		if queueCount != queueBefore {
			t.Fatalf("bounce processing changed outbound_queue count: before=%d after=%d", queueBefore, queueCount)
		}
	})

	t.Run("historical completed jobs are not backfilled", func(t *testing.T) {
		spool := writeOutboundTestSpool(t, "Subject: historical\r\n\r\nbody\r\n")
		var id int64
		err := db.Pool.QueryRow(ctx, `INSERT INTO outbound_queue
			(sender, recipients, original_recipients, spool_path, attempts, done, outcome, last_error, had_permanent_failure)
			VALUES ($1, $2, $2, $3, 10, true, 'failed', 'old failure', true) RETURNING id`,
			sender, []string{"old@example.net"}, spool).Scan(&id)
		if err != nil {
			t.Fatal(err)
		}
		worker.processPendingBounces(ctx)
		if row := readBounceRow(t, ctx, db, id); row.Exists {
			t.Fatalf("historical completed job was backfilled: %+v", row)
		}
	})

	t.Run("maildir failure keeps bounce pending for retry", func(t *testing.T) {
		spool := writeOutboundTestSpool(t, "Subject: maildir\r\n\r\nbody\r\n")
		jobID := insertOutboundJob(t, ctx, db, sender, []string{"bad@example.net"}, spool, 0)
		item := claimOutboundJob(t, ctx, db, jobID)
		if err := db.UpdateQueueResult(ctx, jobID, item.ClaimToken, store.QueueResult{
			Recipients: []string{}, Attempts: 1, Done: true, Outcome: "failed", HadPermanentFailure: true,
			AttemptFailures: []store.RecipientFailure{{Recipient: "bad@example.net", Reason: "550 no user", Permanent: true}},
		}); err != nil {
			t.Fatal(err)
		}
		blockedRoot := filepath.Join(t.TempDir(), "not-a-dir")
		if err := os.WriteFile(blockedRoot, []byte("file"), 0o600); err != nil {
			t.Fatal(err)
		}
		badWorker := &Worker{cfg: config.Config{Hostname: "mail.bounce.test"}, db: db, mail: &maildir.Store{Root: blockedRoot}}
		badWorker.processPendingBounces(ctx)
		if row := readBounceRow(t, ctx, db, jobID); row.Status != "pending" {
			t.Fatalf("maildir failure changed bounce status: %+v", row)
		}
		if _, err := db.Pool.Exec(ctx, `UPDATE outbound_bounces SET claimed_until=now()-interval '1 second' WHERE queue_id=$1`, jobID); err != nil {
			t.Fatal(err)
		}
		worker.processPendingBounces(ctx)
		if row := readBounceRow(t, ctx, db, jobID); row.Status != "delivered" {
			t.Fatalf("retry after maildir failure = %+v", row)
		}
	})

	t.Run("mid-crash deterministic file and lease reclaim", func(t *testing.T) {
		spool := writeOutboundTestSpool(t, "Subject: crash\r\nMessage-ID: <crash@example.net>\r\n\r\nbody\r\n")
		jobID := insertOutboundJob(t, ctx, db, sender, []string{"crash@example.net"}, spool, 0)
		item := claimOutboundJob(t, ctx, db, jobID)
		if err := db.UpdateQueueResult(ctx, jobID, item.ClaimToken, store.QueueResult{
			Recipients: []string{}, Attempts: 1, Done: true, Outcome: "failed", HadPermanentFailure: true,
			AttemptFailures: []store.RecipientFailure{{Recipient: "crash@example.net", Reason: "550 no user", Permanent: true}},
		}); err != nil {
			t.Fatal(err)
		}
		beforeInbox := countMessagesInFolder(t, ctx, db, sender, "INBOX")
		beforeFiles := countMaildirFiles(t, mailStore.Root)
		// Simulate a worker hard-stop after writing the deterministic file but before any
		// bounce file/complete DB update.
		b, err := db.ClaimPendingBounce(ctx)
		if err != nil || b == nil || b.QueueID != jobID {
			t.Fatalf("claim pending bounce = %+v, %v", b, err)
		}
		raw := BuildBounceMessage(b, config.Config{Hostname: "mail.bounce.test"}, b.CreatedAt)
		rel, _, existed, err := mailStore.DeliverNamed(sender, "INBOX", BounceFileName(b.BounceID), bytes.NewReader(raw))
		if err != nil || existed {
			t.Fatalf("DeliverNamed crash setup = rel %q existed=%v err=%v", rel, existed, err)
		}
		if _, err := db.Pool.Exec(ctx, `UPDATE outbound_bounces SET claimed_until=now()-interval '1 second' WHERE queue_id=$1`, jobID); err != nil {
			t.Fatal(err)
		}
		worker.processPendingBounces(ctx)
		if got := countMessagesInFolder(t, ctx, db, sender, "INBOX"); got != beforeInbox+1 {
			t.Fatalf("crash recovery INBOX=%d, want %d", got, beforeInbox+1)
		}
		if got := countMaildirFiles(t, mailStore.Root); got != beforeFiles+1 {
			t.Fatalf("crash recovery file count=%d, want %d", got, beforeFiles+1)
		}
		_, content := bounceMessageContent(t, ctx, db, mailStore, sender)
		if !strings.Contains(content, "Message-ID: "+BounceMessageID(b.BounceID, "mail.bounce.test")) {
			t.Fatalf("crash recovery lost stable Message-ID:\n%s", content)
		}
		if row := readBounceRow(t, ctx, db, jobID); row.Status != "delivered" {
			t.Fatalf("crash recovery status = %+v", row)
		}
		worker.processPendingBounces(ctx)
		if got := countMessagesInFolder(t, ctx, db, sender, "INBOX"); got != beforeInbox+1 {
			t.Fatalf("duplicate after crash recovery: INBOX=%d", got)
		}
	})

	t.Run("ambiguous commit keeps committed file and does not duplicate", func(t *testing.T) {
		spool := writeOutboundTestSpool(t, "Subject: ambiguous\r\n\r\nbody\r\n")
		jobID := insertOutboundJob(t, ctx, db, sender, []string{"amb@example.net"}, spool, 0)
		item := claimOutboundJob(t, ctx, db, jobID)
		if err := db.UpdateQueueResult(ctx, jobID, item.ClaimToken, store.QueueResult{
			Recipients: []string{}, Attempts: 1, Done: true, Outcome: "failed", HadPermanentFailure: true,
			AttemptFailures: []store.RecipientFailure{{Recipient: "amb@example.net", Reason: "550 no user", Permanent: true}},
		}); err != nil {
			t.Fatal(err)
		}
		beforeInbox := countMessagesInFolder(t, ctx, db, sender, "INBOX")
		beforeFiles := countMaildirFiles(t, mailStore.Root)
		ambiguousWorker := &Worker{cfg: config.Config{Hostname: "mail.bounce.test"}, db: db, mail: mailStore}
		ambiguousWorker.completeBounce = func(callCtx context.Context, queueID int64, claimToken, owner, from, subject, relpath string, size int64) error {
			if err := db.CompleteBounceDelivery(callCtx, queueID, claimToken, owner, from, subject, relpath, size); err != nil {
				return err
			}
			return errors.New("connection lost after commit")
		}
		ambiguousWorker.processPendingBounces(ctx)
		if row := readBounceRow(t, ctx, db, jobID); row.Status != "delivered" {
			t.Fatalf("ambiguous commit status = %+v", row)
		}
		if got := countMessagesInFolder(t, ctx, db, sender, "INBOX"); got != beforeInbox+1 {
			t.Fatalf("ambiguous commit INBOX=%d, want %d", got, beforeInbox+1)
		}
		if got := countMaildirFiles(t, mailStore.Root); got != beforeFiles+1 {
			t.Fatalf("ambiguous commit deleted/duplicated file: %d -> %d", beforeFiles, got)
		}
		worker.processPendingBounces(ctx)
		if got := countMaildirFiles(t, mailStore.Root); got != beforeFiles+1 {
			t.Fatalf("ambiguous commit duplicate after retry: %d -> %d", beforeFiles, got)
		}
	})

	t.Run("admin retry and delete race with active bounce", func(t *testing.T) {
		spool := writeOutboundTestSpool(t, "Subject: race\r\n\r\nbody\r\n")
		jobID := insertOutboundJob(t, ctx, db, sender, []string{"race@example.net"}, spool, 9)
		item := claimOutboundJob(t, ctx, db, jobID)
		if err := db.UpdateQueueResult(ctx, jobID, item.ClaimToken, store.QueueResult{
			Recipients: []string{"race@example.net"}, Attempts: 10, Done: true, Outcome: "failed",
			AttemptFailures: []store.RecipientFailure{{Recipient: "race@example.net", Reason: "450 exhausted"}},
		}); err != nil {
			t.Fatal(err)
		}
		claimed, err := db.ClaimPendingBounce(ctx)
		if err != nil || claimed == nil || claimed.QueueID != jobID {
			t.Fatalf("claim pending bounce = %+v, %v", claimed, err)
		}
		if err := db.RetryQueueItem(ctx, jobID); !errors.Is(err, store.ErrQueueItemActive) {
			t.Fatalf("retry while bounce active error = %v, want ErrQueueItemActive", err)
		}
		if _, err := db.DeleteQueueItem(ctx, jobID); !errors.Is(err, store.ErrQueueItemActive) {
			t.Fatalf("delete while bounce active error = %v, want ErrQueueItemActive", err)
		}
		// Expire the bounce claim: retry now converges by suppressing the pending bounce.
		if _, err := db.Pool.Exec(ctx, `UPDATE outbound_bounces SET claimed_until=now()-interval '1 second' WHERE queue_id=$1`, jobID); err != nil {
			t.Fatal(err)
		}
		if err := db.RetryQueueItem(ctx, jobID); err != nil {
			t.Fatalf("retry after claim expiry: %v", err)
		}
		if row := readBounceRow(t, ctx, db, jobID); !row.Exists || row.Status != "suppressed" {
			t.Fatalf("bounce after retry = %+v, want suppressed tombstone", row)
		}
		item = claimOutboundJob(t, ctx, db, jobID)
		if err := db.UpdateQueueResult(ctx, jobID, item.ClaimToken, store.QueueResult{
			Recipients: []string{"race@example.net"}, Attempts: 10, Done: true, Outcome: "failed",
			AttemptFailures: []store.RecipientFailure{{Recipient: "race@example.net", Reason: "450 exhausted"}},
		}); err != nil {
			t.Fatal(err)
		}
		worker.processPendingBounces(ctx)
		if row := readBounceRow(t, ctx, db, jobID); row.Status != "suppressed" {
			t.Fatalf("terminal retry regenerated bounce: %+v", row)
		}
	})

	t.Run("legacy permanent history suppresses terminal bounce", func(t *testing.T) {
		spool := writeOutboundTestSpool(t, "Subject: legacy\r\n\r\nbody\r\n")
		var jobID int64
		err := db.Pool.QueryRow(ctx, `INSERT INTO outbound_queue
			(sender, recipients, original_recipients, spool_path, attempts, outcome, had_permanent_failure)
			VALUES ($1, $2, $2, $3, 1, 'retrying', true) RETURNING id`,
			sender, []string{"legacy@example.net"}, spool).Scan(&jobID)
		if err != nil {
			t.Fatal(err)
		}
		item := claimOutboundJob(t, ctx, db, jobID)
		if err := db.UpdateQueueResult(ctx, jobID, item.ClaimToken, store.QueueResult{
			Recipients: []string{"legacy@example.net"}, Attempts: 2, RetrySecs: 60, Outcome: "retrying",
			HadPermanentFailure: true, LegacyFailureHistory: true,
			AttemptFailures: []store.RecipientFailure{{Recipient: "legacy@example.net", Reason: "450 busy"}},
		}); err != nil {
			t.Fatal(err)
		}
		if row := readBounceRow(t, ctx, db, jobID); !row.Exists || row.Status != "open" {
			t.Fatalf("legacy open row = %+v", row)
		}
		item = claimOutboundJob(t, ctx, db, jobID)
		if err := db.UpdateQueueResult(ctx, jobID, item.ClaimToken, store.QueueResult{
			Recipients: []string{"legacy@example.net"}, Attempts: 10, Done: true, Outcome: "failed",
			HadPermanentFailure: true, LegacyFailureHistory: true,
			AttemptFailures: []store.RecipientFailure{{Recipient: "legacy@example.net", Reason: "450 exhausted"}},
		}); err != nil {
			t.Fatal(err)
		}
		before := countMessagesInFolder(t, ctx, db, sender, "INBOX")
		worker.processPendingBounces(ctx)
		if row := readBounceRow(t, ctx, db, jobID); !row.Exists || row.Status != "suppressed" {
			t.Fatalf("legacy terminal bounce = %+v, want suppressed", row)
		}
		if got := countMessagesInFolder(t, ctx, db, sender, "INBOX"); got != before {
			t.Fatalf("legacy suppressed bounce delivered: %d -> %d", before, got)
		}
	})

	t.Run("recorded file deleted before commit is suppressed not recreated", func(t *testing.T) {
		spool := writeOutboundTestSpool(t, "Subject: deleted\r\n\r\nbody\r\n")
		jobID := insertOutboundJob(t, ctx, db, sender, []string{"del@example.net"}, spool, 0)
		item := claimOutboundJob(t, ctx, db, jobID)
		if err := db.UpdateQueueResult(ctx, jobID, item.ClaimToken, store.QueueResult{
			Recipients: []string{}, Attempts: 1, Done: true, Outcome: "failed", HadPermanentFailure: true,
			AttemptFailures: []store.RecipientFailure{{Recipient: "del@example.net", Reason: "550 no user", Permanent: true}},
		}); err != nil {
			t.Fatal(err)
		}
		before := countMaildirFiles(t, mailStore.Root)
		b, err := db.ClaimPendingBounce(ctx)
		if err != nil || b == nil || b.QueueID != jobID {
			t.Fatalf("claim bounce = %+v, %v", b, err)
		}
		raw := BuildBounceMessage(b, config.Config{Hostname: "mail.bounce.test"}, b.CreatedAt)
		rel, _, existed, err := mailStore.DeliverNamed(sender, "INBOX", BounceFileName(b.BounceID), bytes.NewReader(raw))
		if err != nil || existed {
			t.Fatalf("write bounce setup: %v existed=%v", err, existed)
		}
		if err := db.RecordBounceFile(ctx, b.QueueID, b.ClaimToken, rel); err != nil {
			t.Fatal(err)
		}
		if err := mailStore.Remove(sender, rel); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Pool.Exec(ctx, `UPDATE outbound_bounces SET claimed_until=now()-interval '1 second' WHERE queue_id=$1`, jobID); err != nil {
			t.Fatal(err)
		}
		worker.processPendingBounces(ctx)
		if row := readBounceRow(t, ctx, db, jobID); !row.Exists || row.Status != "suppressed" {
			t.Fatalf("deleted recorded file bounce = %+v, want suppressed", row)
		}
		if got := countMaildirFiles(t, mailStore.Root); got != before {
			t.Fatalf("deleted bounce file was resurrected: %d -> %d", before, got)
		}
	})

	t.Run("corrupt pre-existing bounce file suppresses only that job and later pending continues", func(t *testing.T) {
		makeFailedJob := func(rcpt string) int64 {
			spool := writeOutboundTestSpool(t, "Subject: corrupt\r\n\r\nbody\r\n")
			id := insertOutboundJob(t, ctx, db, sender, []string{rcpt}, spool, 0)
			item := claimOutboundJob(t, ctx, db, id)
			if err := db.UpdateQueueResult(ctx, id, item.ClaimToken, store.QueueResult{
				Recipients: []string{}, Attempts: 1, Done: true, Outcome: "failed", HadPermanentFailure: true,
				AttemptFailures: []store.RecipientFailure{{Recipient: rcpt, Reason: "550 no user", Permanent: true}},
			}); err != nil {
				t.Fatal(err)
			}
			return id
		}
		jobA := makeFailedJob("corrupt-a@example.net")
		badID := readBounceRow(t, ctx, db, jobA).BounceID
		corruptPath := filepath.Join(mailStore.Root, sender, "new", BounceFileName(badID))
		if err := os.MkdirAll(filepath.Dir(corruptPath), 0o700); err != nil {
			t.Fatal(err)
		}
		corruptBytes := []byte("partial corrupt file\r\n")
		if err := os.WriteFile(corruptPath, corruptBytes, 0o600); err != nil {
			t.Fatal(err)
		}
		jobB := makeFailedJob("corrupt-b@example.net")
		beforeRows := countMessagesInFolder(t, ctx, db, sender, "INBOX")
		beforeFiles := countMaildirFiles(t, mailStore.Root)
		worker.processPendingBounces(ctx)
		if row := readBounceRow(t, ctx, db, jobA); row.Status != "suppressed" {
			t.Fatalf("corrupt job A status = %+v, want suppressed", row)
		}
		if row := readBounceRow(t, ctx, db, jobB); row.Status != "delivered" {
			t.Fatalf("later job B status = %+v, want delivered", row)
		}
		gotCorrupt, err := os.ReadFile(corruptPath)
		if err != nil || !bytes.Equal(gotCorrupt, corruptBytes) {
			t.Fatalf("corrupt existing file was modified/removed: err=%v content=%q", err, gotCorrupt)
		}
		var traceA int
		if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM messages WHERE owner_email=$1 AND relpath LIKE '%' || $2 || '%'`,
			sender, BounceFileName(badID)).Scan(&traceA); err != nil {
			t.Fatal(err)
		}
		if traceA != 0 {
			t.Fatalf("corrupt job A was indexed: %d", traceA)
		}
		if got := countMessagesInFolder(t, ctx, db, sender, "INBOX"); got != beforeRows+1 {
			t.Fatalf("later job B not delivered: INBOX=%d want %d", got, beforeRows+1)
		}
		if got := countMaildirFiles(t, mailStore.Root); got != beforeFiles+1 {
			t.Fatalf("file count after later delivery=%d want %d", got, beforeFiles+1)
		}
	})

	t.Run("broken user directory does not starve later user and backs off", func(t *testing.T) {
		const badUser = "bad-user@example.com"
		const goodUser = "good-user@example.com"
		addOutboundTestUser(t, ctx, db, badUser)
		addOutboundTestUser(t, ctx, db, goodUser)
		makeFailedJobFor := func(owner, rcpt string) int64 {
			spool := writeOutboundTestSpool(t, "Subject: isolation\r\n\r\nbody\r\n")
			id := insertOutboundJob(t, ctx, db, owner, []string{rcpt}, spool, 0)
			item := claimOutboundJob(t, ctx, db, id)
			if err := db.UpdateQueueResult(ctx, id, item.ClaimToken, store.QueueResult{
				Recipients: []string{}, Attempts: 1, Done: true, Outcome: "failed", HadPermanentFailure: true,
				AttemptFailures: []store.RecipientFailure{{Recipient: rcpt, Reason: "550 no user", Permanent: true}},
			}); err != nil {
				t.Fatal(err)
			}
			return id
		}
		badJob := makeFailedJobFor(badUser, "bad-rcpt@example.net")
		goodJob := makeFailedJobFor(goodUser, "good-rcpt@example.net")

		faultRoot := t.TempDir()
		faultStore := &maildir.Store{Root: faultRoot}
		// A regular file where the bad user's Maildir directory should be simulates a broken
		// user directory without relying on chmod permissions.
		faultPath := filepath.Join(faultRoot, badUser)
		if err := os.WriteFile(faultPath, []byte("not a directory"), 0o600); err != nil {
			t.Fatal(err)
		}
		faultWorker := &Worker{cfg: config.Config{Hostname: "mail.bounce.test"}, db: db, mail: faultStore}
		faultWorker.processPendingBounces(ctx)

		if row := readBounceRow(t, ctx, db, badJob); row.Status != "pending" {
			t.Fatalf("bad user bounce status = %+v, want pending", row)
		}
		if row := readBounceRow(t, ctx, db, goodJob); row.Status != "delivered" {
			t.Fatalf("good user bounce status = %+v, want delivered in same pass", row)
		}
		if got := countMessagesInFolder(t, ctx, db, badUser, "INBOX"); got != 0 {
			t.Fatalf("bad user INBOX rows = %d, want 0", got)
		}
		if got := countMessagesInFolder(t, ctx, db, goodUser, "INBOX"); got != 1 {
			t.Fatalf("good user INBOX rows = %d, want 1", got)
		}
		var claimed1, claimed2 time.Time
		if err := db.Pool.QueryRow(ctx, `SELECT claimed_until FROM outbound_bounces WHERE queue_id=$1`, badJob).Scan(&claimed1); err != nil {
			t.Fatal(err)
		}
		if !claimed1.After(time.Now()) {
			t.Fatalf("bad bounce claimed_until = %v, want future backoff", claimed1)
		}
		// A second pass must not immediately reclaim or retry the backed-off bad item.
		faultWorker.processPendingBounces(ctx)
		if err := db.Pool.QueryRow(ctx, `SELECT claimed_until FROM outbound_bounces WHERE queue_id=$1`, badJob).Scan(&claimed2); err != nil {
			t.Fatal(err)
		}
		if !claimed2.Equal(claimed1) {
			t.Fatalf("bad bounce was immediately reclaimed: %v -> %v", claimed1, claimed2)
		}
		if got := countMessagesInFolder(t, ctx, db, goodUser, "INBOX"); got != 1 {
			t.Fatalf("good user duplicate delivery = %d, want 1", got)
		}
		if row := readBounceRow(t, ctx, db, badJob); row.Status != "pending" {
			t.Fatalf("bad bounce status after second pass = %+v, want pending", row)
		}
		// Repairing the directory and expiring the backoff lets the bad item converge later.
		if _, err := db.Pool.Exec(ctx, `UPDATE outbound_bounces SET claimed_until=now()-interval '1 second' WHERE queue_id=$1`, badJob); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(faultPath); err != nil {
			t.Fatal(err)
		}
		faultWorker.processPendingBounces(ctx)
		if row := readBounceRow(t, ctx, db, badJob); row.Status != "delivered" {
			t.Fatalf("repaired bad user bounce status = %+v, want delivered", row)
		}
		if got := countMessagesInFolder(t, ctx, db, badUser, "INBOX"); got != 1 {
			t.Fatalf("bad user INBOX rows after repair = %d, want 1", got)
		}
		if got := countMessagesInFolder(t, ctx, db, goodUser, "INBOX"); got != 1 {
			t.Fatalf("good user INBOX rows changed after repair = %d", got)
		}
	})
	t.Run("concurrent workers deliver one file and one row", func(t *testing.T) {
		spool := writeOutboundTestSpool(t, "Subject: concurrent bounce\r\n\r\nbody\r\n")
		jobID := insertOutboundJob(t, ctx, db, sender, []string{"conc@example.net"}, spool, 0)
		item := claimOutboundJob(t, ctx, db, jobID)
		if err := db.UpdateQueueResult(ctx, jobID, item.ClaimToken, store.QueueResult{
			Recipients: []string{}, Attempts: 1, Done: true, Outcome: "failed", HadPermanentFailure: true,
			AttemptFailures: []store.RecipientFailure{{Recipient: "conc@example.net", Reason: "550 no user", Permanent: true}},
		}); err != nil {
			t.Fatal(err)
		}
		beforeRows := countMessagesInFolder(t, ctx, db, sender, "INBOX")
		beforeFiles := countMaildirFiles(t, mailStore.Root)
		w1 := &Worker{cfg: config.Config{Hostname: "mail.bounce.test"}, db: db, mail: mailStore}
		w2 := &Worker{cfg: config.Config{Hostname: "mail.bounce.test"}, db: db, mail: mailStore}
		var wg sync.WaitGroup
		wg.Add(2)
		go func() { defer wg.Done(); w1.processPendingBounces(ctx) }()
		go func() { defer wg.Done(); w2.processPendingBounces(ctx) }()
		wg.Wait()
		if got := countMessagesInFolder(t, ctx, db, sender, "INBOX"); got != beforeRows+1 {
			t.Fatalf("concurrent workers INBOX rows = %d, want %d", got, beforeRows+1)
		}
		if got := countMaildirFiles(t, mailStore.Root); got != beforeFiles+1 {
			t.Fatalf("concurrent workers files = %d, want %d", got, beforeFiles+1)
		}
	})
}
