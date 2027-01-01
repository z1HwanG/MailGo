package webapi

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/z1HwanG/MailGo/internal/backup"
	"github.com/z1HwanG/MailGo/internal/config"
	"github.com/z1HwanG/MailGo/internal/maildir"
	"github.com/z1HwanG/MailGo/internal/outbound"
	"github.com/z1HwanG/MailGo/internal/store"
)

func claimAndWriteDsnForBackupTest(t *testing.T, ctx context.Context, db *store.DB, mailStore *maildir.Store, sender string, jobID int64, host string) string {
	t.Helper()
	b, err := db.ClaimPendingBounce(ctx)
	if err != nil || b == nil || b.QueueID != jobID {
		t.Fatalf("claim pending bounce for job %d = %+v, %v", jobID, b, err)
	}
	raw := outbound.BuildBounceMessage(b, config.Config{Hostname: host}, b.CreatedAt)
	rel, _, existed, err := mailStore.DeliverNamed(sender, "INBOX", outbound.BounceFileName(b.BounceID), bytes.NewReader(raw))
	if err != nil || existed {
		t.Fatalf("DeliverNamed legacy DSN file: existed=%v err=%v", existed, err)
	}
	return rel
}

func readMaildirTreeForTest(t *testing.T, root string) map[string][]byte {
	t.Helper()
	files := map[string][]byte{}
	err := filepath.Walk(root, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			if os.IsNotExist(walkErr) {
				return nil
			}
			return walkErr
		}
		if info == nil || info.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		files[filepath.ToSlash(rel)] = data
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestBackupFiltersUnindexedBounceDsnPostgres(t *testing.T) {
	dsnURL := os.Getenv("MAILGO_TEST_DATABASE_URL")
	if dsnURL == "" {
		t.Skip("set MAILGO_TEST_DATABASE_URL to a disposable PostgreSQL database to run this test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	srcDB := newIsolatedBackupSchemaDB(t, ctx, dsnURL, "bwdsn")
	const sender = "sender@example.com"
	const host = "mail.backup.test"
	if err := srcDB.AddUser(ctx, sender, "{{SECRET_5t6a7b8c9d}}", false); err != nil {
		t.Fatal(err)
	}
	srcMail := &maildir.Store{Root: t.TempDir()}
	srcWorker := outbound.New(config.Config{Hostname: host}, srcDB)
	srcWorker.EnableLocalDelivery(srcMail, nil)

	// Legal delivered DSN whose original queue/bounce rows were later deleted.
	legalAJob := createSyncBounceJob(t, ctx, srcDB, sender)
	srcWorker.ProcessPendingBounces(ctx)
	legalAStatus, legalABounceID, _ := readSyncBounceStatus(t, ctx, srcDB, legalAJob)
	if legalAStatus != "delivered" || legalABounceID == "" {
		t.Fatalf("legal A bounce state = %q id=%q", legalAStatus, legalABounceID)
	}
	var legalARel string
	if err := srcDB.Pool.QueryRow(ctx, `SELECT relpath FROM messages WHERE owner_email=$1 AND relpath LIKE '%' || $2 || '%'`,
		sender, outbound.BounceFileName(legalABounceID)).Scan(&legalARel); err != nil {
		t.Fatal(err)
	}
	if _, err := srcDB.DeleteQueueItem(ctx, legalAJob); err != nil {
		t.Fatalf("delete delivered queue A: %v", err)
	}
	if _, _, exists := readSyncBounceStatus(t, ctx, srcDB, legalAJob); exists {
		t.Fatal("queue delete did not cascade bounce rows for legal A")
	}

	// Legal delivered DSN moved to Archive and flag-renamed before its queue was deleted.
	legalBJob := createSyncBounceJob(t, ctx, srcDB, sender)
	srcWorker.ProcessPendingBounces(ctx)
	legalBStatus, legalBBounceID, _ := readSyncBounceStatus(t, ctx, srcDB, legalBJob)
	if legalBStatus != "delivered" || legalBBounceID == "" {
		t.Fatalf("legal B bounce state = %q id=%q", legalBStatus, legalBBounceID)
	}
	var legalBRel string
	if err := srcDB.Pool.QueryRow(ctx, `SELECT relpath FROM messages WHERE owner_email=$1 AND relpath LIKE '%' || $2 || '%'`,
		sender, outbound.BounceFileName(legalBBounceID)).Scan(&legalBRel); err != nil {
		t.Fatal(err)
	}
	movedRel, err := srcMail.MoveFile(sender, legalBRel, "Archive")
	if err != nil {
		t.Fatalf("move legal B: %v", err)
	}
	if _, err := srcDB.Pool.Exec(ctx, `UPDATE messages SET folder='Archive', relpath=$3 WHERE owner_email=$1 AND relpath=$2`,
		sender, legalBRel, movedRel); err != nil {
		t.Fatal(err)
	}
	legalBFinalRel, err := srcMail.SyncFlags(sender, movedRel, []string{`\Seen`}, true)
	if err != nil {
		t.Fatalf("flag rename legal B: %v", err)
	}
	if _, err := srcDB.Pool.Exec(ctx, `UPDATE messages SET relpath=$3, flags=$4 WHERE owner_email=$1 AND relpath=$2`,
		sender, movedRel, legalBFinalRel, []string{`\Seen`}); err != nil {
		t.Fatal(err)
	}
	if _, err := srcDB.DeleteQueueItem(ctx, legalBJob); err != nil {
		t.Fatalf("delete delivered queue B: %v", err)
	}

	// Ordinary unindexed mail must always stay in archives.
	ordinaryRel, _, err := srcMail.Deliver(sender, "INBOX", strings.NewReader("Subject: ordinary unindexed\r\n\r\nkeep me\r\n"))
	if err != nil {
		t.Fatal(err)
	}

	// Unsubmitted pending DSN file left on disk before RecordBounceFile/commit.
	pendingJob := createSyncBounceJob(t, ctx, srcDB, sender)
	pendingRel := claimAndWriteDsnForBackupTest(t, ctx, srcDB, srcMail, sender, pendingJob, host)

	// Deleted-queue leftover DSN file (queue row and bounce row gone).
	deletedJob := createSyncBounceJob(t, ctx, srcDB, sender)
	deletedRel := claimAndWriteDsnForBackupTest(t, ctx, srcDB, srcMail, sender, deletedJob, host)
	expireBounceClaimForTest(t, ctx, srcDB, deletedJob)
	if _, err := srcDB.DeleteQueueItem(ctx, deletedJob); err != nil {
		t.Fatalf("delete leftover queue: %v", err)
	}

	// Admin-retry cancelled DSN file (suppressed tombstone, file stays unpublished).
	cancelledJob := createSyncBounceJob(t, ctx, srcDB, sender)
	cancelledRel := claimAndWriteDsnForBackupTest(t, ctx, srcDB, srcMail, sender, cancelledJob, host)
	expireBounceClaimForTest(t, ctx, srcDB, cancelledJob)
	if err := srcDB.RetryQueueItem(ctx, cancelledJob); err != nil {
		t.Fatalf("cancel pending bounce via retry: %v", err)
	}
	if status, _, _ := readSyncBounceStatus(t, ctx, srcDB, cancelledJob); status != "suppressed" {
		t.Fatalf("cancelled bounce status = %q, want suppressed", status)
	}

	// Verify the test data really has two indexed legal DSNs and three unindexed DSN files.
	var legalRows int
	if err := srcDB.Pool.QueryRow(ctx, `SELECT count(*) FROM messages WHERE owner_email=$1`, sender).Scan(&legalRows); err != nil {
		t.Fatal(err)
	}
	if legalRows != 2 {
		t.Fatalf("source indexed DSN rows = %d, want 2", legalRows)
	}
	sourceBefore := readMaildirTreeForTest(t, srcMail.Root)
	if len(sourceBefore) != 6 {
		t.Fatalf("source Maildir file count = %d, want 6", len(sourceBefore))
	}

	backupDir := t.TempDir()
	srcBackups := &backup.Service{Dir: backupDir, Maildir: srcMail.Root, Export: srcDB, AllowPlaintext: true}
	info, err := srcBackups.Create(ctx)
	if err != nil {
		t.Fatalf("create backup: %v", err)
	}
	manifest, err := srcBackups.Verify(info.Name)
	if err != nil {
		t.Fatalf("verify backup: %v", err)
	}
	maildirEntries := map[string]bool{}
	for name := range manifest.Files {
		if strings.HasPrefix(name, "maildir/") {
			maildirEntries[strings.TrimPrefix(name, "maildir/")] = true
		}
	}
	wantIncluded := []string{
		sender + "/" + ordinaryRel,
		sender + "/" + legalARel,
		sender + "/" + legalBFinalRel,
	}
	wantExcluded := []string{
		sender + "/" + pendingRel,
		sender + "/" + deletedRel,
		sender + "/" + cancelledRel,
	}
	for _, want := range wantIncluded {
		if !maildirEntries[want] {
			t.Fatalf("archive missing expected file %s; entries=%v", want, maildirEntries)
		}
	}
	for _, excluded := range wantExcluded {
		if maildirEntries[excluded] {
			t.Fatalf("archive included unpublished/cancelled/deleted DSN %s", excluded)
		}
	}
	if len(maildirEntries) != len(wantIncluded) {
		t.Fatalf("archive maildir entries = %d, want %d: %v", len(maildirEntries), len(wantIncluded), maildirEntries)
	}

	// Restore the verified archive into a clean target database/Maildir and reindex like the
	// admin restore path does, proving only intended files become visible.
	tgtDB := newIsolatedBackupSchemaDB(t, ctx, dsnURL, "bwdst")
	tgtMail := &maildir.Store{Root: t.TempDir()}
	tgtBackups := &backup.Service{Dir: backupDir, Maildir: tgtMail.Root, Export: tgtDB}
	rows, err := tgtBackups.ReadCoreRows(info.Name)
	if err != nil {
		t.Fatalf("read core rows: %v", err)
	}
	flagRows, err := tgtBackups.ReadMessageFlags(info.Name)
	if err != nil {
		t.Fatalf("read flag rows: %v", err)
	}
	if err := tgtDB.RestoreCoreRows(ctx, rows); err != nil {
		t.Fatalf("restore core rows: %v", err)
	}
	stage, err := tgtBackups.StageRestore(ctx, info.Name, tgtMail.Root)
	if err != nil {
		t.Fatalf("stage restore: %v", err)
	}
	commitStats, commitErr := stage.Commit(ctx)
	_ = stage.Close()
	if commitErr != nil {
		t.Fatalf("commit restore: %v", commitErr)
	}
	if commitStats.FilesRestored != len(wantIncluded) {
		t.Fatalf("restored files = %d, want %d", commitStats.FilesRestored, len(wantIncluded))
	}
	tgtSrv := &Server{cfg: config.Config{MaildirRoot: tgtMail.Root}, db: tgtDB, mail: tgtMail}
	indexStats, err := tgtSrv.reindexRestoredMaildir(ctx, commitStats.RestoredPaths, flagRows)
	if err != nil {
		t.Fatalf("reindex restored maildir: %v", err)
	}
	if indexStats.Indexed != len(wantIncluded) || indexStats.Failed != 0 {
		t.Fatalf("reindex stats = %+v, want %d indexed no failures", indexStats, len(wantIncluded))
	}
	var tgtRows int
	if err := tgtDB.Pool.QueryRow(ctx, `SELECT count(*) FROM messages WHERE owner_email=$1`, sender).Scan(&tgtRows); err != nil {
		t.Fatal(err)
	}
	if tgtRows != len(wantIncluded) {
		t.Fatalf("target indexed rows = %d, want %d", tgtRows, len(wantIncluded))
	}
	for _, rel := range []string{ordinaryRel, legalARel} {
		var folder string
		if err := tgtDB.Pool.QueryRow(ctx, `SELECT folder FROM messages WHERE owner_email=$1 AND relpath=$2`, sender, rel).Scan(&folder); err != nil {
			t.Fatalf("restored row %s: %v", rel, err)
		}
		if folder != "INBOX" {
			t.Fatalf("restored %s folder = %q, want INBOX", rel, folder)
		}
	}
	var movedFolder string
	var movedFlags []string
	if err := tgtDB.Pool.QueryRow(ctx, `SELECT folder, flags FROM messages WHERE owner_email=$1 AND relpath=$2`,
		sender, legalBFinalRel).Scan(&movedFolder, &movedFlags); err != nil {
		t.Fatalf("restored moved/flags DSN row: %v", err)
	}
	if movedFolder != "Archive" || !containsStringForTest(movedFlags, `\Seen`) {
		t.Fatalf("restored moved/flags DSN = folder %q flags %v", movedFolder, movedFlags)
	}
	for _, rel := range []string{pendingRel, deletedRel, cancelledRel} {
		var n int
		if err := tgtDB.Pool.QueryRow(ctx, `SELECT count(*) FROM messages WHERE owner_email=$1 AND relpath=$2`, sender, rel).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Fatalf("unpublished DSN %s became visible after restore reindex", rel)
		}
	}
	restoredFiles := readMaildirTreeForTest(t, tgtMail.Root)
	if len(restoredFiles) != len(wantIncluded) {
		t.Fatalf("target restored file count = %d, want %d", len(restoredFiles), len(wantIncluded))
	}
	for _, rel := range wantIncluded {
		if !bytes.Equal(restoredFiles[rel], sourceBefore[rel]) {
			t.Fatalf("restored file %s content differs from source", rel)
		}
	}

	// Source data and archive remain unchanged after backup/restore.
	sourceAfter := readMaildirTreeForTest(t, srcMail.Root)
	if len(sourceAfter) != len(sourceBefore) {
		t.Fatalf("source file count changed: %d -> %d", len(sourceBefore), len(sourceAfter))
	}
	for rel, want := range sourceBefore {
		if !bytes.Equal(sourceAfter[rel], want) {
			t.Fatalf("source file %s changed after backup/restore", rel)
		}
	}
	var sourceRowsAfter int
	if err := srcDB.Pool.QueryRow(ctx, `SELECT count(*) FROM messages WHERE owner_email=$1`, sender).Scan(&sourceRowsAfter); err != nil {
		t.Fatal(err)
	}
	if sourceRowsAfter != legalRows {
		t.Fatalf("source index rows changed: %d -> %d", legalRows, sourceRowsAfter)
	}
}

func containsStringForTest(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
