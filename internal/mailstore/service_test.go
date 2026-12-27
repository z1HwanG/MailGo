package mailstore

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/z1HwanG/MailGo/internal/maildir"
	"github.com/z1HwanG/MailGo/internal/store"
)

type testMetadata struct {
	rows                     map[int64]store.MessageMeta
	updateFailures           int
	moveFailures             int
	deleteFailures           int
	insertFailures           int
	insertCommitThenFailures int
	updateErr                error
	updateCalls              int
	moveCalls                int
	deleteCalls              int
	insertCalls              int
	nextID                   int64
}

func (m *testMetadata) ListFolderMessages(_ context.Context, owner, folder string) ([]store.MessageMeta, error) {
	var out []store.MessageMeta
	for _, row := range m.rows {
		if row.OwnerEmail == owner && row.Folder == folder {
			out = append(out, row)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (m *testMetadata) GetMessageByUID(_ context.Context, owner string, id int64) (store.MessageMeta, error) {
	row, ok := m.rows[id]
	if !ok || row.OwnerEmail != owner {
		return store.MessageMeta{}, store.ErrMessageNotFound
	}
	return row, nil
}

func (m *testMetadata) EnsureMailbox(_ context.Context, _, _ string) (uint32, error) {
	return 1, nil
}

func (m *testMetadata) InsertMessageAt(_ context.Context, owner, folder, relpath string, flags []string, size int64) (uint32, error) {
	m.insertCalls++
	if m.insertFailures > 0 {
		m.insertFailures--
		return 0, errors.New("injected insert database failure")
	}
	if m.nextID == 0 {
		m.nextID = 1
		for id := range m.rows {
			if id >= m.nextID {
				m.nextID = id + 1
			}
		}
	}
	id := m.nextID
	m.nextID++
	if flags == nil {
		flags = []string{}
	}
	m.rows[id] = store.MessageMeta{
		ID: id, OwnerEmail: owner, Folder: folder, RelPath: relpath,
		Flags: append([]string{}, flags...), SizeBytes: size,
	}
	if m.insertCommitThenFailures > 0 {
		m.insertCommitThenFailures--
		return 0, errors.New("injected insert database failure after commit")
	}
	return uint32(id), nil
}

func (m *testMetadata) UpdateMessageRelAndFlagsIfPath(_ context.Context, owner string, id int64, newRel string, flags []string, expectedRel string) error {
	m.updateCalls++
	if m.updateFailures > 0 {
		m.updateFailures--
		if m.updateErr != nil {
			return m.updateErr
		}
		return errors.New("injected flag database failure")
	}
	row, ok := m.rows[id]
	if !ok || row.OwnerEmail != owner || row.RelPath != expectedRel {
		return fmt.Errorf("%w for message %d", store.ErrMaildirPathChanged, id)
	}
	row.RelPath = newRel
	row.Flags = append([]string{}, flags...)
	m.rows[id] = row
	return nil
}

func (m *testMetadata) MoveMessageRelIfPath(_ context.Context, owner string, id int64, folder, newRel, expectedFolder, expectedRel string) error {
	m.moveCalls++
	if m.moveFailures > 0 {
		m.moveFailures--
		return errors.New("injected move database failure")
	}
	row, ok := m.rows[id]
	if !ok || row.OwnerEmail != owner || row.Folder != expectedFolder || row.RelPath != expectedRel {
		return fmt.Errorf("%w for message %d", store.ErrMaildirPathChanged, id)
	}
	row.Folder = folder
	row.RelPath = newRel
	m.rows[id] = row
	return nil
}

func (m *testMetadata) DeleteMessageRow(_ context.Context, owner string, id int64, relpath string) error {
	m.deleteCalls++
	if m.deleteFailures > 0 {
		m.deleteFailures--
		return errors.New("injected delete database failure")
	}
	row, ok := m.rows[id]
	if !ok || row.OwnerEmail != owner || row.RelPath != relpath {
		return fmt.Errorf("%w for message %d", store.ErrMaildirPathChanged, id)
	}
	delete(m.rows, id)
	return nil
}

func newServiceFixture(t *testing.T) (*Service, *testMetadata, *maildir.Store, string, store.MessageMeta) {
	t.Helper()
	const email = "alice@example.com"
	files := &maildir.Store{Root: t.TempDir()}
	rel, _, err := files.Deliver(email, "INBOX", strings.NewReader("Subject: hi\r\n\r\nhello"))
	if err != nil {
		t.Fatal(err)
	}
	meta := &testMetadata{rows: map[int64]store.MessageMeta{
		1: {ID: 1, OwnerEmail: email, Folder: "INBOX", RelPath: rel, Flags: []string{}},
	}, nextID: 2}
	return New(meta, files), meta, files, email, meta.rows[1]
}

type faultFiles struct {
	*maildir.Store
	purgeFailures int
}

func (f *faultFiles) Purge(ownerEmail, relpath string) error {
	if f.purgeFailures > 0 {
		f.purgeFailures--
		return errors.New("injected purge failure")
	}
	return f.Store.Purge(ownerEmail, relpath)
}

func TestSetFlagsDatabaseFailureRestoresFileAndRetries(t *testing.T) {
	svc, meta, files, email, message := newServiceFixture(t)
	meta.updateFailures = 1

	err := svc.SetFlags(context.Background(), email, message, []string{`\Seen`})
	if err == nil {
		t.Fatal("expected database failure to be returned")
	}
	if meta.rows[1].RelPath != message.RelPath || len(meta.rows[1].Flags) != 0 {
		t.Fatalf("metadata changed on failed update: %+v", meta.rows[1])
	}
	assertReadable(t, files, email, message.RelPath)

	if err := svc.SetFlags(context.Background(), email, message, []string{`\Seen`}); err != nil {
		t.Fatalf("retry failed: %v", err)
	}
	if meta.rows[1].RelPath == message.RelPath {
		t.Fatal("retry did not record the renamed path")
	}
	if !hasFlag(meta.rows[1].Flags, `\Seen`) || !hasFlag(maildir.FlagsFromRelPath(meta.rows[1].RelPath), `\Seen`) {
		t.Fatalf("retry did not persist flags consistently: %+v", meta.rows[1])
	}
}

func TestSetFlagsConflictRestoresFile(t *testing.T) {
	svc, meta, files, email, message := newServiceFixture(t)
	meta.updateFailures = 1
	meta.updateErr = fmt.Errorf("%w for message 1", store.ErrMaildirPathChanged)

	err := svc.SetFlags(context.Background(), email, message, []string{`\Seen`})
	if !errors.Is(err, store.ErrMaildirPathChanged) {
		t.Fatalf("expected path conflict, got %v", err)
	}
	assertReadable(t, files, email, message.RelPath)
}

func TestSetFlagsFileFailureLeavesDatabaseUntouched(t *testing.T) {
	svc, meta, files, email, message := newServiceFixture(t)
	if err := files.Remove(email, message.RelPath); err != nil {
		t.Fatal(err)
	}
	if err := svc.SetFlags(context.Background(), email, message, []string{`\Seen`}); err == nil {
		t.Fatal("expected missing Maildir file to fail")
	}
	if meta.updateCalls != 0 {
		t.Fatalf("database update called %d times after file failure", meta.updateCalls)
	}
}

func TestMoveDatabaseFailureRestoresExactPathAndRetries(t *testing.T) {
	svc, meta, files, email, message := newServiceFixture(t)
	if !strings.HasPrefix(message.RelPath, "new/") {
		t.Fatalf("fixture path = %q, want INBOX/new", message.RelPath)
	}
	meta.moveFailures = 1

	if _, err := svc.Move(context.Background(), email, message, "Archive"); err == nil {
		t.Fatal("expected move database failure")
	}
	if meta.rows[1].Folder != "INBOX" || meta.rows[1].RelPath != message.RelPath {
		t.Fatalf("metadata changed on failed move: %+v", meta.rows[1])
	}
	assertReadable(t, files, email, message.RelPath)

	updated, err := svc.Move(context.Background(), email, message, "Archive")
	if err != nil {
		t.Fatalf("retry failed: %v", err)
	}
	if updated.Folder != "Archive" || !strings.HasPrefix(updated.RelPath, ".Archive/cur/") {
		t.Fatalf("unexpected moved metadata: %+v", updated)
	}
	assertReadable(t, files, email, updated.RelPath)
}

func TestMoveFileFailureLeavesDatabaseUntouched(t *testing.T) {
	svc, meta, files, email, message := newServiceFixture(t)
	if err := files.Remove(email, message.RelPath); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Move(context.Background(), email, message, "Archive"); err == nil {
		t.Fatal("expected missing Maildir file to fail")
	}
	if meta.moveCalls != 0 {
		t.Fatalf("database move called %d times after file failure", meta.moveCalls)
	}
}

func TestDeleteDatabaseFailureRestoresFileAndRetries(t *testing.T) {
	svc, meta, files, email, message := newServiceFixture(t)
	meta.deleteFailures = 1

	if err := svc.Delete(context.Background(), email, message); err == nil {
		t.Fatal("expected delete database failure")
	}
	if _, ok := meta.rows[1]; !ok {
		t.Fatal("metadata row deleted despite database failure")
	}
	assertReadable(t, files, email, message.RelPath)
	staged, err := filepath.Glob(filepath.Join(files.UserDir(email), "tmp", ".mailgo-delete-*"))
	if err != nil || len(staged) != 0 {
		t.Fatalf("staged files remain after rollback: %v err=%v", staged, err)
	}

	if err := svc.Delete(context.Background(), email, message); err != nil {
		t.Fatalf("retry failed: %v", err)
	}
	if _, ok := meta.rows[1]; ok {
		t.Fatal("metadata row still exists after successful retry")
	}
	if _, err := files.Open(email, message.RelPath); !os.IsNotExist(err) {
		t.Fatalf("message file still exists after delete: %v", err)
	}
}

func TestDeleteFileFailureLeavesDatabaseUntouched(t *testing.T) {
	svc, meta, files, email, message := newServiceFixture(t)
	if err := files.Remove(email, message.RelPath); err != nil {
		t.Fatal(err)
	}
	if err := svc.Delete(context.Background(), email, message); err == nil {
		t.Fatal("expected missing Maildir file to fail")
	}
	if meta.deleteCalls != 0 {
		t.Fatalf("database delete called %d times after file failure", meta.deleteCalls)
	}
}

func TestDeletePurgeFailureReturnsErrorAndLeavesObservableOrphan(t *testing.T) {
	svc, meta, files, email, message := newServiceFixture(t)
	faults := &faultFiles{Store: files, purgeFailures: 1}
	svc = New(meta, faults)
	var logBuf bytes.Buffer
	oldWriter := log.Writer()
	log.SetOutput(&logBuf)
	t.Cleanup(func() { log.SetOutput(oldWriter) })

	err := svc.Delete(context.Background(), email, message)
	if !errors.Is(err, ErrDeleteCleanup) {
		t.Fatalf("expected ErrDeleteCleanup, got %v", err)
	}
	if _, ok := meta.rows[message.ID]; ok {
		t.Fatal("index row should be deleted before purge failure is reported")
	}
	if _, err := files.Open(email, message.RelPath); !os.IsNotExist(err) {
		t.Fatalf("message path should be absent after staging, got %v", err)
	}
	staged, err := filepath.Glob(filepath.Join(files.UserDir(email), "tmp", ".mailgo-delete-*"))
	if err != nil || len(staged) != 1 {
		t.Fatalf("staged orphan = %v, err=%v", staged, err)
	}
	if !strings.Contains(logBuf.String(), "maildir orphan:") {
		t.Fatalf("expected observable orphan log, got %q", logBuf.String())
	}
	stagedRel, err := filepath.Rel(files.UserDir(email), staged[0])
	if err != nil {
		t.Fatal(err)
	}
	if err := faults.Purge(email, filepath.ToSlash(stagedRel)); err != nil {
		t.Fatalf("cleanup retry failed: %v", err)
	}
}

func TestCopyInsertFailureCleansCopiedFileAndRetries(t *testing.T) {
	svc, meta, files, email, message := newServiceFixture(t)
	meta.insertFailures = 1

	if _, err := svc.Copy(context.Background(), email, message, "Archive"); err == nil {
		t.Fatal("expected copy insert failure")
	}
	destFiles, err := filepath.Glob(filepath.Join(files.UserDir(email), ".Archive", "new", "*"))
	if err != nil || len(destFiles) != 0 {
		t.Fatalf("copied files remain after insert failure: %v err=%v", destFiles, err)
	}
	if len(meta.rows) != 1 {
		t.Fatalf("metadata rows changed on copy insert failure: %+v", meta.rows)
	}
	assertReadable(t, files, email, message.RelPath)

	copied, err := svc.Copy(context.Background(), email, message, "Archive")
	if err != nil {
		t.Fatalf("copy retry failed: %v", err)
	}
	if copied.ID == message.ID || copied.Folder != "Archive" || !strings.HasPrefix(copied.RelPath, ".Archive/new/") {
		t.Fatalf("unexpected copied metadata: %+v", copied)
	}
	assertReadable(t, files, email, copied.RelPath)
}

func TestCopyInsertErrorAfterCommitIsRecognized(t *testing.T) {
	svc, meta, files, email, message := newServiceFixture(t)
	meta.insertCommitThenFailures = 1

	copied, err := svc.Copy(context.Background(), email, message, "Archive")
	if err != nil {
		t.Fatalf("committed copy reported as failure: %v", err)
	}
	if copied.ID != 2 || copied.RelPath == message.RelPath {
		t.Fatalf("unexpected committed copy metadata: %+v", copied)
	}
	if len(meta.rows) != 2 || meta.rows[2].RelPath != copied.RelPath {
		t.Fatalf("committed copy row missing: %+v", meta.rows)
	}
	assertReadable(t, files, email, copied.RelPath)
}

func hasFlag(flags []string, target string) bool {
	for _, flag := range flags {
		if strings.EqualFold(flag, target) {
			return true
		}
	}
	return false
}

func assertReadable(t *testing.T, files *maildir.Store, email, relpath string) {
	t.Helper()
	rc, err := files.Open(email, relpath)
	if err != nil {
		t.Fatalf("open %s: %v", relpath, err)
	}
	if err := rc.Close(); err != nil {
		t.Fatalf("close %s: %v", relpath, err)
	}
}
