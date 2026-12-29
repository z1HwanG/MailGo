package webapi

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/z1HwanG/MailGo/internal/config"
	"github.com/z1HwanG/MailGo/internal/maildir"
	"github.com/z1HwanG/MailGo/internal/outbound"
	"github.com/z1HwanG/MailGo/internal/store"
)

func createSyncBounceJob(t *testing.T, ctx context.Context, db *store.DB, sender string) int64 {
	t.Helper()
	spool := filepath.Join(t.TempDir(), "job.eml")
	if err := os.WriteFile(spool, []byte("Subject: sync crash\r\n\r\nbody\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var id int64
	if err := db.Pool.QueryRow(ctx, `INSERT INTO outbound_queue
		(sender, recipients, original_recipients, spool_path, outcome)
		VALUES ($1, $2, $2, $3, 'pending') RETURNING id`,
		sender, []string{"failed@example.net"}, spool).Scan(&id); err != nil {
		t.Fatal(err)
	}
	claimed := claimSyncJob(t, ctx, db, id)
	if err := db.UpdateQueueResult(ctx, id, claimed.ClaimToken, store.QueueResult{
		Recipients: []string{"failed@example.net"}, Attempts: 10, Done: true, Outcome: "failed", HadPermanentFailure: true,
		AttemptFailures: []store.RecipientFailure{{Recipient: "failed@example.net", Reason: "550 no user", Permanent: true}},
		OriginalSubject: "sync crash", OriginalMessageID: "<sync-crash@example.net>",
	}); err != nil {
		t.Fatal(err)
	}
	return id
}

func claimSyncJob(t *testing.T, ctx context.Context, db *store.DB, id int64) store.QueueItem {
	t.Helper()
	_, _ = db.Pool.Exec(ctx, `UPDATE outbound_queue SET next_attempt_at=now() WHERE id=$1`, id)
	items, err := db.ClaimPendingExcluding(ctx, 50, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range items {
		if item.ID == id {
			return item
		}
	}
	t.Fatalf("queue job %d not claimed", id)
	return store.QueueItem{}
}

func expireBounceClaimForTest(t *testing.T, ctx context.Context, db *store.DB, queueID int64) {
	t.Helper()
	if _, err := db.Pool.Exec(ctx, `UPDATE outbound_bounces
		SET claimed_until=now()-interval '1 second' WHERE queue_id=$1`, queueID); err != nil {
		t.Fatal(err)
	}
}

func countSyncINBOX(t *testing.T, ctx context.Context, db *store.DB, owner string) int {
	t.Helper()
	var n int
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM messages WHERE owner_email=$1 AND folder='INBOX'`, owner).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func countSyncFiles(t *testing.T, root string) int {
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

func countSyncTraceRows(t *testing.T, ctx context.Context, db *store.DB, owner, basename string) int {
	t.Helper()
	var n int
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM messages
		WHERE owner_email=$1 AND relpath LIKE '%' || $2 || '%'`, owner, basename).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func readSyncBounceStatus(t *testing.T, ctx context.Context, db *store.DB, queueID int64) (status, bounceID string, exists bool) {
	t.Helper()
	err := db.Pool.QueryRow(ctx, `SELECT status, bounce_id FROM outbound_bounces WHERE queue_id=$1`, queueID).Scan(&status, &bounceID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", false
	}
	if err != nil {
		t.Fatal(err)
	}
	return status, bounceID, true
}

func TestBounceSyncMaildirRecoveryPostgres(t *testing.T) {
	dsn := os.Getenv("MAILGO_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set MAILGO_TEST_DATABASE_URL to a disposable PostgreSQL database to run this test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	db := newIsolatedBackupSchemaDB(t, ctx, dsn, "bwsync")
	const sender = "sender@example.com"
	if err := db.AddUser(ctx, sender, "{{SECRET_5t6a7b8c9d}}", false); err != nil {
		t.Fatal(err)
	}
	mailStore := &maildir.Store{Root: t.TempDir()}
	cfg := config.Config{Hostname: "mail.sync.test", MaildirRoot: mailStore.Root}
	syncSrv := &Server{cfg: cfg, db: db, mail: mailStore}
	worker := outbound.New(cfg, db)
	worker.EnableLocalDelivery(mailStore, nil)

	claimAndWriteCrashFile := func(queueDB *store.DB, storeRoot *maildir.Store, jobID int64, host string) (*store.PendingBounce, string) {
		t.Helper()
		b, err := queueDB.ClaimPendingBounce(ctx)
		if err != nil || b == nil || b.QueueID != jobID {
			t.Fatalf("claim pending bounce for %d = %+v, %v", jobID, b, err)
		}
		raw := outbound.BuildBounceMessage(b, config.Config{Hostname: host}, b.CreatedAt)
		rel, _, existed, err := storeRoot.DeliverNamed(sender, "INBOX", outbound.BounceFileName(b.BounceID), bytes.NewReader(raw))
		if err != nil || existed {
			t.Fatalf("DeliverNamed crash file: existed=%v err=%v", existed, err)
		}
		return b, rel
	}

	t.Run("syncMaildir skips unpublished crash file and ordinary mail still indexes", func(t *testing.T) {
		beforeRows := countSyncINBOX(t, ctx, db, sender)
		if _, _, err := mailStore.Deliver(sender, "INBOX", strings.NewReader("Subject: ordinary\r\n\r\nhello\r\n")); err != nil {
			t.Fatal(err)
		}
		beforeFiles := countSyncFiles(t, mailStore.Root)
		jobID := createSyncBounceJob(t, ctx, db, sender)
		b, _ := claimAndWriteCrashFile(db, mailStore, jobID, cfg.Hostname)
		if got := countSyncFiles(t, mailStore.Root); got != beforeFiles+1 {
			t.Fatalf("file count after crash setup = %d, want %d", got, beforeFiles+1)
		}
		stats, err := syncSrv.syncMaildir(ctx, sender)
		if err != nil {
			t.Fatalf("syncMaildir before reclaim: %v", err)
		}
		if stats.Skipped == 0 {
			t.Fatalf("syncMaildir did not skip unpublished DSN: %+v", stats)
		}
		if got := countSyncINBOX(t, ctx, db, sender); got != beforeRows+1 {
			t.Fatalf("INBOX rows after pre-reclaim sync = %d, want only ordinary mail %d", got, beforeRows+1)
		}
		if got := countSyncTraceRows(t, ctx, db, sender, outbound.BounceFileName(b.BounceID)); got != 0 {
			t.Fatalf("unpublished DSN was indexed before commit: %d rows", got)
		}
		expireBounceClaimForTest(t, ctx, db, jobID)
		worker.ProcessPendingBounces(ctx)
		status, _, _ := readSyncBounceStatus(t, ctx, db, jobID)
		if status != "delivered" {
			t.Fatalf("bounce status after reclaim = %q, want delivered", status)
		}
		if got := countSyncINBOX(t, ctx, db, sender); got != beforeRows+2 {
			t.Fatalf("INBOX rows after reclaim = %d, want ordinary + one bounce = %d", got, beforeRows+2)
		}
		if got := countSyncTraceRows(t, ctx, db, sender, outbound.BounceFileName(b.BounceID)); got != 1 {
			t.Fatalf("trace rows after reclaim = %d, want 1", got)
		}
		if got := countSyncFiles(t, mailStore.Root); got != beforeFiles+1 {
			t.Fatalf("files after reclaim = %d, want %d", got, beforeFiles+1)
		}
		if _, err := syncSrv.syncMaildir(ctx, sender); err != nil {
			t.Fatalf("syncMaildir after recovery: %v", err)
		}
		if got := countSyncTraceRows(t, ctx, db, sender, outbound.BounceFileName(b.BounceID)); got != 1 {
			t.Fatalf("trace rows after post-recovery sync = %d, want 1", got)
		}
		if got := countSyncINBOX(t, ctx, db, sender); got != beforeRows+2 {
			t.Fatalf("duplicate rows after post-recovery sync = %d, want %d", got, beforeRows+2)
		}
	})

	t.Run("deleted unindexed crash file is delivered once on reclaim", func(t *testing.T) {
		beforeRows := countSyncINBOX(t, ctx, db, sender)
		beforeFiles := countSyncFiles(t, mailStore.Root)
		jobID := createSyncBounceJob(t, ctx, db, sender)
		b, rel := claimAndWriteCrashFile(db, mailStore, jobID, cfg.Hostname)
		if _, err := syncSrv.syncMaildir(ctx, sender); err != nil {
			t.Fatalf("syncMaildir before delete: %v", err)
		}
		if got := countSyncTraceRows(t, ctx, db, sender, outbound.BounceFileName(b.BounceID)); got != 0 {
			t.Fatalf("unpublished DSN indexed before delete: %d", got)
		}
		if err := mailStore.Remove(sender, rel); err != nil {
			t.Fatalf("remove unindexed crash file: %v", err)
		}
		expireBounceClaimForTest(t, ctx, db, jobID)
		worker.ProcessPendingBounces(ctx)
		if got := countSyncTraceRows(t, ctx, db, sender, outbound.BounceFileName(b.BounceID)); got != 1 {
			t.Fatalf("trace rows after reclaim = %d, want 1", got)
		}
		if got := countSyncINBOX(t, ctx, db, sender); got != beforeRows+1 {
			t.Fatalf("INBOX rows after reclaim = %d, want %d", got, beforeRows+1)
		}
		if got := countSyncFiles(t, mailStore.Root); got != beforeFiles+1 {
			t.Fatalf("files after reclaim = %d, want %d", got, beforeFiles+1)
		}
	})

	t.Run("syncMaildir after reclaim completion does not duplicate", func(t *testing.T) {
		beforeRows := countSyncINBOX(t, ctx, db, sender)
		beforeFiles := countSyncFiles(t, mailStore.Root)
		jobID := createSyncBounceJob(t, ctx, db, sender)
		b, _ := claimAndWriteCrashFile(db, mailStore, jobID, cfg.Hostname)
		expireBounceClaimForTest(t, ctx, db, jobID)
		worker.ProcessPendingBounces(ctx)
		if got := countSyncINBOX(t, ctx, db, sender); got != beforeRows+1 {
			t.Fatalf("rows after recovery before sync = %d, want %d", got, beforeRows+1)
		}
		if _, err := syncSrv.syncMaildir(ctx, sender); err != nil {
			t.Fatalf("syncMaildir after reclaim: %v", err)
		}
		if got := countSyncTraceRows(t, ctx, db, sender, outbound.BounceFileName(b.BounceID)); got != 1 {
			t.Fatalf("trace rows after post-reclaim sync = %d, want 1", got)
		}
		if got := countSyncFiles(t, mailStore.Root); got != beforeFiles+1 {
			t.Fatalf("files after sync = %d, want %d", got, beforeFiles+1)
		}
	})

	t.Run("explicit index trace move and flag rename before reclaim do not duplicate", func(t *testing.T) {
		for _, mode := range []string{"move", "flag"} {
			beforeFiles := countSyncFiles(t, mailStore.Root)
			jobID := createSyncBounceJob(t, ctx, db, sender)
			b, rel := claimAndWriteCrashFile(db, mailStore, jobID, cfg.Hostname)
			base := outbound.BounceFileName(b.BounceID)
			info, err := os.Stat(filepath.Join(mailStore.Root, sender, filepath.FromSlash(rel)))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := db.InsertMessageAt(ctx, sender, "INBOX", rel, []string{}, info.Size()); err != nil {
				t.Fatalf("seed explicit trace: %v", err)
			}
			var newRel string
			if mode == "move" {
				newRel, err = mailStore.MoveFile(sender, rel, "Archive")
				if err != nil {
					t.Fatalf("MoveFile: %v", err)
				}
				if _, err := db.Pool.Exec(ctx, `UPDATE messages SET folder='Archive', relpath=$3 WHERE owner_email=$1 AND relpath=$2`,
					sender, rel, newRel); err != nil {
					t.Fatal(err)
				}
			} else {
				newRel, err = mailStore.SyncFlags(sender, rel, []string{`\Seen`}, true)
				if err != nil {
					t.Fatalf("SyncFlags: %v", err)
				}
				if _, err := db.Pool.Exec(ctx, `UPDATE messages SET relpath=$3, flags=$4 WHERE owner_email=$1 AND relpath=$2`,
					sender, rel, newRel, []string{`\Seen`}); err != nil {
					t.Fatal(err)
				}
			}
			expireBounceClaimForTest(t, ctx, db, jobID)
			worker.ProcessPendingBounces(ctx)
			if got := countSyncTraceRows(t, ctx, db, sender, base); got != 1 {
				t.Fatalf("%s before reclaim created duplicate rows: %d", mode, got)
			}
			var storedRel string
			if err := db.Pool.QueryRow(ctx, `SELECT relpath FROM messages WHERE owner_email=$1 AND relpath LIKE '%' || $2 || '%'`,
				sender, base).Scan(&storedRel); err != nil || storedRel != newRel {
				t.Fatalf("%s trace path changed: got %q want %q err=%v", mode, storedRel, newRel, err)
			}
			if got := countSyncFiles(t, mailStore.Root); got != beforeFiles+1 {
				t.Fatalf("%s changed file count = %d, want %d", mode, got, beforeFiles+1)
			}
			if mode == "move" {
				if _, err := os.Stat(filepath.Join(mailStore.Root, sender, filepath.FromSlash(rel))); !os.IsNotExist(err) {
					t.Fatalf("old move source recreated: %v", err)
				}
			}
			if _, err := syncSrv.syncMaildir(ctx, sender); err != nil {
				t.Fatalf("sync after %s recovery: %v", mode, err)
			}
			if got := countSyncTraceRows(t, ctx, db, sender, base); got != 1 {
				t.Fatalf("%s post-sync created duplicate trace: %d", mode, got)
			}
		}
	})

	t.Run("expired lease admin retry leaves unpublished file invisible", func(t *testing.T) {
		beforeRows := countSyncINBOX(t, ctx, db, sender)
		beforeFiles := countSyncFiles(t, mailStore.Root)
		jobID := createSyncBounceJob(t, ctx, db, sender)
		b, _ := claimAndWriteCrashFile(db, mailStore, jobID, cfg.Hostname)
		if err := db.RetryQueueItem(ctx, jobID); !errors.Is(err, store.ErrQueueItemActive) {
			t.Fatalf("retry while bounce lease active error = %v, want ErrQueueItemActive", err)
		}
		expireBounceClaimForTest(t, ctx, db, jobID)
		if err := db.RetryQueueItem(ctx, jobID); err != nil {
			t.Fatalf("retry after lease expiry: %v", err)
		}
		status, _, _ := readSyncBounceStatus(t, ctx, db, jobID)
		if status != "suppressed" {
			t.Fatalf("bounce status after retry = %q, want suppressed", status)
		}
		if _, err := syncSrv.syncMaildir(ctx, sender); err != nil {
			t.Fatalf("syncMaildir after retry: %v", err)
		}
		if got := countSyncTraceRows(t, ctx, db, sender, outbound.BounceFileName(b.BounceID)); got != 0 {
			t.Fatalf("cancelled DSN became visible through sync: %d rows", got)
		}
		worker.ProcessPendingBounces(ctx)
		if got := countSyncINBOX(t, ctx, db, sender); got != beforeRows {
			t.Fatalf("cancelled DSN delivered: rows %d -> %d", beforeRows, got)
		}
		if got := countSyncFiles(t, mailStore.Root); got != beforeFiles+1 {
			t.Fatalf("unpublished leftover file changed unexpectedly: %d -> %d", beforeFiles, got)
		}
	})

	t.Run("expired lease admin delete leaves unpublished file invisible", func(t *testing.T) {
		beforeRows := countSyncINBOX(t, ctx, db, sender)
		beforeFiles := countSyncFiles(t, mailStore.Root)
		jobID := createSyncBounceJob(t, ctx, db, sender)
		b, _ := claimAndWriteCrashFile(db, mailStore, jobID, cfg.Hostname)
		if _, err := db.DeleteQueueItem(ctx, jobID); !errors.Is(err, store.ErrQueueItemActive) {
			t.Fatalf("delete while bounce lease active error = %v, want ErrQueueItemActive", err)
		}
		expireBounceClaimForTest(t, ctx, db, jobID)
		if _, err := db.DeleteQueueItem(ctx, jobID); err != nil {
			t.Fatalf("delete after lease expiry: %v", err)
		}
		if _, _, exists := readSyncBounceStatus(t, ctx, db, jobID); exists {
			t.Fatal("deleted queue left bounce row behind")
		}
		if _, err := syncSrv.syncMaildir(ctx, sender); err != nil {
			t.Fatalf("syncMaildir after delete: %v", err)
		}
		if got := countSyncTraceRows(t, ctx, db, sender, outbound.BounceFileName(b.BounceID)); got != 0 {
			t.Fatalf("deleted-job DSN became visible through sync: %d rows", got)
		}
		worker.ProcessPendingBounces(ctx)
		if got := countSyncINBOX(t, ctx, db, sender); got != beforeRows {
			t.Fatalf("deleted-job DSN delivered: rows %d -> %d", beforeRows, got)
		}
		if got := countSyncFiles(t, mailStore.Root); got != beforeFiles+1 {
			t.Fatalf("unpublished leftover file changed unexpectedly: %d -> %d", beforeFiles, got)
		}
	})

	t.Run("restored old bounce stays unchanged while reused queue id gets new identity", func(t *testing.T) {
		oldDB := newIsolatedBackupSchemaDB(t, ctx, dsn, "bwold")
		if err := oldDB.AddUser(ctx, sender, "{{SECRET_5t6a7b8c9d}}", false); err != nil {
			t.Fatal(err)
		}
		oldStore := &maildir.Store{Root: t.TempDir()}
		oldCfg := config.Config{Hostname: "mail.old.test", MaildirRoot: oldStore.Root}
		oldWorker := outbound.New(oldCfg, oldDB)
		oldWorker.EnableLocalDelivery(oldStore, nil)
		oldJobID := createSyncBounceJob(t, ctx, oldDB, sender)
		oldWorker.ProcessPendingBounces(ctx)
		oldStatus, oldBounceID, _ := readSyncBounceStatus(t, ctx, oldDB, oldJobID)
		if oldStatus != "delivered" || oldBounceID == "" {
			t.Fatalf("old bounce state = %q id=%q", oldStatus, oldBounceID)
		}
		var oldRel string
		if err := oldDB.Pool.QueryRow(ctx, `SELECT relpath FROM messages WHERE owner_email=$1 AND folder='INBOX'`, sender).Scan(&oldRel); err != nil {
			t.Fatal(err)
		}
		oldRaw, err := os.ReadFile(filepath.Join(oldStore.Root, sender, filepath.FromSlash(oldRel)))
		if err != nil {
			t.Fatal(err)
		}
		oldBasename := outbound.BounceFileName(oldBounceID)
		if !strings.Contains(oldRel, oldBasename) {
			t.Fatalf("old relpath %q does not contain %q", oldRel, oldBasename)
		}

		newDB := newIsolatedBackupSchemaDB(t, ctx, dsn, "bwnew")
		if err := newDB.AddUser(ctx, sender, "{{SECRET_5t6a7b8c9d}}", false); err != nil {
			t.Fatal(err)
		}
		newStore := &maildir.Store{Root: t.TempDir()}
		newCfg := config.Config{Hostname: "mail.new.test", MaildirRoot: newStore.Root}
		newSrv := &Server{cfg: newCfg, db: newDB, mail: newStore}
		newWorker := outbound.New(newCfg, newDB)
		newWorker.EnableLocalDelivery(newStore, nil)
		restoredPath := filepath.Join(newStore.Root, sender, filepath.FromSlash(oldRel))
		if err := os.MkdirAll(filepath.Dir(restoredPath), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(restoredPath, oldRaw, 0o600); err != nil {
			t.Fatal(err)
		}
		// Normal sync must not publish a DSN whose delivered row does not exist in this DB.
		if _, err := newSrv.syncMaildir(ctx, sender); err != nil {
			t.Fatalf("normal sync of restored DSN: %v", err)
		}
		if got := countSyncTraceRows(t, ctx, newDB, sender, oldBasename); got != 0 {
			t.Fatalf("normal sync published unknown DSN: %d", got)
		}
		// Explicit restore reindexing must still index the restored DSN without queue rows.
		stats, err := newSrv.reindexRestoredMaildir(ctx, []string{sender + "/" + oldRel}, nil)
		if err != nil || stats.Indexed != 1 {
			t.Fatalf("reindexRestoredMaildir = %+v, %v", stats, err)
		}
		var oldRowID int64
		var oldRowRel, oldRowSender, oldRowSubject string
		var oldRowSize int64
		if err := newDB.Pool.QueryRow(ctx, `SELECT id, relpath, size_bytes, sender, subject FROM messages
			WHERE owner_email=$1 AND relpath=$2`, sender, oldRel).Scan(&oldRowID, &oldRowRel, &oldRowSize, &oldRowSender, &oldRowSubject); err != nil {
			t.Fatal(err)
		}
		newJobID := createSyncBounceJob(t, ctx, newDB, sender)
		if newJobID != oldJobID {
			t.Fatalf("fresh DB did not reuse queue id: old=%d new=%d", oldJobID, newJobID)
		}
		newWorker.ProcessPendingBounces(ctx)
		newStatus, newBounceID, _ := readSyncBounceStatus(t, ctx, newDB, newJobID)
		if newStatus != "delivered" || newBounceID == "" || newBounceID == oldBounceID {
			t.Fatalf("new bounce state = %q id=%q old id=%q", newStatus, newBounceID, oldBounceID)
		}
		if got := countSyncINBOX(t, ctx, newDB, sender); got != 2 {
			t.Fatalf("restored + new bounce INBOX rows = %d, want 2", got)
		}
		if got := countSyncFiles(t, newStore.Root); got != 2 {
			t.Fatalf("restored + new bounce files = %d, want 2", got)
		}
		newRaw, err := os.ReadFile(restoredPath)
		if err != nil || !bytes.Equal(newRaw, oldRaw) {
			t.Fatalf("old restored bounce file changed: err=%v", err)
		}
		var afterID int64
		var afterRel, afterSender, afterSubject string
		var afterSize int64
		if err := newDB.Pool.QueryRow(ctx, `SELECT id, relpath, size_bytes, sender, subject FROM messages
			WHERE owner_email=$1 AND relpath=$2`, sender, oldRel).Scan(&afterID, &afterRel, &afterSize, &afterSender, &afterSubject); err != nil {
			t.Fatal(err)
		}
		if afterID != oldRowID || afterRel != oldRowRel || afterSize != oldRowSize || afterSender != oldRowSender || afterSubject != oldRowSubject {
			t.Fatalf("old restored index row changed: before=%d/%s/%d/%q/%q after=%d/%s/%d/%q/%q",
				oldRowID, oldRowRel, oldRowSize, oldRowSender, oldRowSubject, afterID, afterRel, afterSize, afterSender, afterSubject)
		}
		var newRel string
		if err := newDB.Pool.QueryRow(ctx, `SELECT relpath FROM messages WHERE owner_email=$1 AND relpath LIKE '%' || $2 || '%'`,
			sender, outbound.BounceFileName(newBounceID)).Scan(&newRel); err != nil {
			t.Fatal(err)
		}
		if newRel == oldRel {
			t.Fatalf("new bounce reused old relpath %q", newRel)
		}
		rc, err := newStore.Open(sender, newRel)
		if err != nil {
			t.Fatal(err)
		}
		newContent, readErr := io.ReadAll(rc)
		_ = rc.Close()
		if readErr != nil {
			t.Fatal(readErr)
		}
		if !strings.Contains(string(newContent), outbound.BounceMessageID(newBounceID, newCfg.Hostname)) {
			t.Fatalf("new bounce missing new identity Message-ID:\n%s", newContent)
		}
		if strings.Contains(string(newContent), outbound.BounceMessageID(oldBounceID, oldCfg.Hostname)) {
			t.Fatalf("new bounce reused old identity:\n%s", newContent)
		}
	})
}
