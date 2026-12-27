package imapsrv

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/emersion/go-imap/v2"
	"github.com/z1HwanG/MailGo/internal/maildir"
	"github.com/z1HwanG/MailGo/internal/mailstore"
	"github.com/z1HwanG/MailGo/internal/store"
)

type imapTestMetadata struct {
	rows         map[int64]store.MessageMeta
	updateFailAt int
	moveFailAt   int
	deleteFailAt int
	insertFailAt int
	updateCalls  int
	moveCalls    int
	deleteCalls  int
	insertCalls  int
	nextID       int64
}

func (m *imapTestMetadata) ListFolderMessages(_ context.Context, owner, folder string) ([]store.MessageMeta, error) {
	var out []store.MessageMeta
	for _, row := range m.rows {
		if row.OwnerEmail == owner && row.Folder == folder {
			out = append(out, row)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (m *imapTestMetadata) GetMessageByUID(_ context.Context, owner string, id int64) (store.MessageMeta, error) {
	row, ok := m.rows[id]
	if !ok || row.OwnerEmail != owner {
		return store.MessageMeta{}, store.ErrMessageNotFound
	}
	return row, nil
}

func (m *imapTestMetadata) EnsureMailbox(_ context.Context, _, _ string) (uint32, error) {
	return 1, nil
}

func (m *imapTestMetadata) InsertMessageAt(_ context.Context, owner, folder, relpath string, flags []string, size int64) (uint32, error) {
	m.insertCalls++
	if m.insertFailAt == m.insertCalls {
		return 0, errors.New("injected move insert database failure")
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
	return uint32(id), nil
}

func (m *imapTestMetadata) UpdateMessageRelAndFlagsIfPath(_ context.Context, owner string, id int64, newRel string, flags []string, expectedRel string) error {
	m.updateCalls++
	if m.updateFailAt == m.updateCalls {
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

func (m *imapTestMetadata) MoveMessageRelIfPath(_ context.Context, owner string, id int64, folder, newRel, expectedFolder, expectedRel string) error {
	m.moveCalls++
	if m.moveFailAt == m.moveCalls {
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

func (m *imapTestMetadata) DeleteMessageRow(_ context.Context, owner string, id int64, relpath string) error {
	m.deleteCalls++
	if m.deleteFailAt == m.deleteCalls {
		return errors.New("injected delete database failure")
	}
	row, ok := m.rows[id]
	if !ok || row.OwnerEmail != owner || row.RelPath != relpath {
		return fmt.Errorf("%w for message %d", store.ErrMaildirPathChanged, id)
	}
	delete(m.rows, id)
	return nil
}

type imapFaultFiles struct {
	*maildir.Store
	failSyncAt  int
	failMoveAt  int
	failStageAt int
	failCopyAt  int
	failPurgeAt int
	syncCalls   int
	moveCalls   int
	stageCalls  int
	copyCalls   int
	purgeCalls  int
}

func (f *imapFaultFiles) SyncFlags(owner, relpath string, flags []string, syncSeen bool) (string, error) {
	f.syncCalls++
	if f.failSyncAt == f.syncCalls {
		return "", errors.New("injected maildir flag failure")
	}
	return f.Store.SyncFlags(owner, relpath, flags, syncSeen)
}

func (f *imapFaultFiles) MoveFile(owner, srcRel, dstFolder string) (string, error) {
	f.moveCalls++
	if f.failMoveAt == f.moveCalls {
		return "", errors.New("injected maildir move failure")
	}
	return f.Store.MoveFile(owner, srcRel, dstFolder)
}

func (f *imapFaultFiles) StageRemove(owner, relpath string) (string, error) {
	f.stageCalls++
	if f.failStageAt == f.stageCalls {
		return "", errors.New("injected maildir remove failure")
	}
	return f.Store.StageRemove(owner, relpath)
}

func (f *imapFaultFiles) CopyTo(ownerEmail, srcRel, dstFolder string, flags []string) (string, int64, error) {
	f.copyCalls++
	if f.failCopyAt == f.copyCalls {
		return "", 0, errors.New("injected maildir copy failure")
	}
	return f.Store.CopyTo(ownerEmail, srcRel, dstFolder, flags)
}

func (f *imapFaultFiles) Purge(ownerEmail, relpath string) error {
	f.purgeCalls++
	if f.failPurgeAt == f.purgeCalls {
		return errors.New("injected maildir purge failure")
	}
	return f.Store.Purge(ownerEmail, relpath)
}

func newIMAPTest(t *testing.T, flagsByID map[int64][]string) (*session, *imapTestMetadata, *imapFaultFiles, string) {
	t.Helper()
	const email = "alice@example.com"
	files := &imapFaultFiles{Store: &maildir.Store{Root: t.TempDir()}}
	meta := &imapTestMetadata{rows: map[int64]store.MessageMeta{}, nextID: 100}
	ids := make([]int64, 0, len(flagsByID))
	for id := range flagsByID {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		rel, _, err := files.Deliver(email, "INBOX", strings.NewReader("Subject: hi\r\n\r\nhello"))
		if err != nil {
			t.Fatal(err)
		}
		meta.rows[id] = store.MessageMeta{
			ID: id, OwnerEmail: email, Folder: "INBOX", RelPath: rel, Flags: flagsByID[id],
		}
	}
	server := &Server{mail: files.Store, messages: mailstore.New(meta, files)}
	return &session{s: server, email: email, selected: "INBOX"}, meta, files, email
}

type recordingExpungeWriter struct {
	seqs []uint32
}

func (w *recordingExpungeWriter) WriteExpunge(seq uint32) error {
	w.seqs = append(w.seqs, seq)
	return nil
}

type recordingMoveWriter struct {
	events   []string
	copyData *imap.CopyData
}

func (w *recordingMoveWriter) WriteCopyData(data *imap.CopyData) error {
	w.events = append(w.events, "copy")
	w.copyData = data
	return nil
}

func (w *recordingMoveWriter) WriteExpunge(seq uint32) error {
	w.events = append(w.events, fmt.Sprintf("expunge:%d", seq))
	return nil
}

func TestStoreFlagsDatabaseFailureRestoresAndRetries(t *testing.T) {
	se, meta, files, email := newIMAPTest(t, map[int64][]string{1: {}})
	original := meta.rows[1]
	meta.updateFailAt = 1
	storeFlags := &imap.StoreFlags{Op: imap.StoreFlagsAdd, Flags: []imap.Flag{imap.FlagSeen}, Silent: true}

	if err := se.Store(nil, imap.SeqSet{{Start: 1, Stop: 1}}, storeFlags, nil); err == nil {
		t.Fatal("expected STORE database failure")
	}
	if row := meta.rows[1]; row.RelPath != original.RelPath || len(row.Flags) != 0 {
		t.Fatalf("failed STORE changed metadata: %+v", row)
	}
	assertReadable(t, files.Store, email, original.RelPath)

	if err := se.Store(nil, imap.SeqSet{{Start: 1, Stop: 1}}, storeFlags, nil); err != nil {
		t.Fatalf("retry STORE failed: %v", err)
	}
	if meta.rows[1].RelPath == original.RelPath || !containsFlag(meta.rows[1].Flags, imap.FlagSeen) {
		t.Fatalf("retry STORE did not persist renamed file: row=%+v", meta.rows[1])
	}
}

func TestStoreFlagsFileFailureLeavesDatabaseUntouched(t *testing.T) {
	se, meta, files, email := newIMAPTest(t, map[int64][]string{1: {}})
	original := meta.rows[1]
	files.failSyncAt = 1
	storeFlags := &imap.StoreFlags{Op: imap.StoreFlagsAdd, Flags: []imap.Flag{imap.FlagSeen}, Silent: true}
	if err := se.Store(nil, imap.SeqSet{{Start: 1, Stop: 1}}, storeFlags, nil); err == nil {
		t.Fatal("expected STORE file failure")
	}
	if meta.updateCalls != 0 {
		t.Fatalf("database update called %d times after file failure", meta.updateCalls)
	}
	assertReadable(t, files.Store, email, original.RelPath)
}

func TestExpungeDatabaseFailureSkipsResponseAndRetryConverges(t *testing.T) {
	se, meta, files, email := newIMAPTest(t, map[int64][]string{1: {`\Deleted`}})
	original := meta.rows[1]
	meta.deleteFailAt = 1
	writer := &recordingExpungeWriter{}

	if err := se.expunge(context.Background(), writer, nil); err == nil {
		t.Fatal("expected EXPUNGE database failure")
	}
	if len(writer.seqs) != 0 {
		t.Fatalf("EXPUNGE response written for failed delete: %v", writer.seqs)
	}
	if _, ok := meta.rows[1]; !ok {
		t.Fatal("row removed despite EXPUNGE failure")
	}
	assertReadable(t, files.Store, email, original.RelPath)

	if err := se.expunge(context.Background(), writer, nil); err != nil {
		t.Fatalf("retry EXPUNGE failed: %v", err)
	}
	if len(writer.seqs) != 1 || writer.seqs[0] != 1 {
		t.Fatalf("retry EXPUNGE responses = %v, want [1]", writer.seqs)
	}
}

func TestExpungeFileFailureSkipsResponseAndRetryConverges(t *testing.T) {
	se, meta, files, email := newIMAPTest(t, map[int64][]string{1: {`\Deleted`}})
	original := meta.rows[1]
	files.failStageAt = 1
	writer := &recordingExpungeWriter{}

	if err := se.expunge(context.Background(), writer, nil); err == nil {
		t.Fatal("expected EXPUNGE file failure")
	}
	if len(writer.seqs) != 0 {
		t.Fatalf("EXPUNGE response written for failed file removal: %v", writer.seqs)
	}
	if meta.deleteCalls != 0 {
		t.Fatalf("database delete called %d times after file failure", meta.deleteCalls)
	}
	assertReadable(t, files.Store, email, original.RelPath)

	if err := se.expunge(context.Background(), writer, nil); err != nil {
		t.Fatalf("retry EXPUNGE failed: %v", err)
	}
	if len(writer.seqs) != 1 {
		t.Fatalf("retry EXPUNGE responses = %v", writer.seqs)
	}
}

func TestExpungePurgeFailureReturnsErrorWithoutResponse(t *testing.T) {
	se, meta, files, email := newIMAPTest(t, map[int64][]string{1: {`\Deleted`}})
	original := meta.rows[1]
	files.failPurgeAt = 1
	writer := &recordingExpungeWriter{}

	err := se.expunge(context.Background(), writer, nil)
	if !errors.Is(err, mailstore.ErrDeleteCleanup) {
		t.Fatalf("expected ErrDeleteCleanup, got %v", err)
	}
	if len(writer.seqs) != 0 {
		t.Fatalf("EXPUNGE response written despite purge failure: %v", writer.seqs)
	}
	if _, ok := meta.rows[1]; ok {
		t.Fatal("index row should be removed before purge failure is reported")
	}
	if _, err := files.Store.Open(email, original.RelPath); !os.IsNotExist(err) {
		t.Fatalf("message path should be absent after staging, got %v", err)
	}
	staged, err := filepath.Glob(filepath.Join(files.UserDir(email), "tmp", ".mailgo-delete-*"))
	if err != nil || len(staged) != 1 {
		t.Fatalf("staged orphan = %v, err=%v", staged, err)
	}
	if err := se.expunge(context.Background(), writer, nil); err != nil {
		t.Fatalf("retry after committed delete failed: %v", err)
	}
	if len(writer.seqs) != 0 {
		t.Fatalf("retry wrote EXPUNGE for already removed row: %v", writer.seqs)
	}
}

func TestMoveCopyFileFailureLeavesDatabaseUntouched(t *testing.T) {
	se, meta, files, email := newIMAPTest(t, map[int64][]string{1: {}})
	original := meta.rows[1]
	files.failCopyAt = 1
	writer := &recordingMoveWriter{}
	if err := se.move(context.Background(), writer, imap.SeqSet{{Start: 1, Stop: 1}}, "Archive"); err == nil {
		t.Fatal("expected MOVE copy file failure")
	}
	if meta.insertCalls != 0 || meta.deleteCalls != 0 || len(writer.events) != 0 {
		t.Fatalf("MOVE touched db/responded after copy failure: insert=%d delete=%d events=%v",
			meta.insertCalls, meta.deleteCalls, writer.events)
	}
	assertReadable(t, files.Store, email, original.RelPath)
}

func TestMoveInsertDatabaseFailureCleansCopyAndRetries(t *testing.T) {
	se, meta, files, email := newIMAPTest(t, map[int64][]string{1: {}})
	original := meta.rows[1]
	meta.insertFailAt = 1
	writer := &recordingMoveWriter{}

	if err := se.move(context.Background(), writer, imap.SeqSet{{Start: 1, Stop: 1}}, "Archive"); err == nil {
		t.Fatal("expected MOVE insert database failure")
	}
	if len(meta.rows) != 1 || meta.deleteCalls != 0 || len(writer.events) != 0 {
		t.Fatalf("failed insert left rows or responses: rows=%+v delete=%d events=%v",
			meta.rows, meta.deleteCalls, writer.events)
	}
	destFiles, err := filepath.Glob(filepath.Join(files.UserDir(email), ".Archive", "new", "*"))
	if err != nil || len(destFiles) != 0 {
		t.Fatalf("copied files remain after insert failure: %v err=%v", destFiles, err)
	}
	assertReadable(t, files.Store, email, original.RelPath)

	if err := se.move(context.Background(), writer, imap.SeqSet{{Start: 1, Stop: 1}}, "Archive"); err != nil {
		t.Fatalf("retry MOVE failed: %v", err)
	}
	if len(writer.events) != 2 || writer.events[0] != "copy" || writer.events[1] != "expunge:1" {
		t.Fatalf("MOVE responses out of order: %v", writer.events)
	}
}

func TestMoveSourceDeleteDatabaseFailureRollsBackDestinationAndRetries(t *testing.T) {
	se, meta, files, email := newIMAPTest(t, map[int64][]string{1: {}})
	original := meta.rows[1]
	meta.deleteFailAt = 1
	writer := &recordingMoveWriter{}

	if err := se.move(context.Background(), writer, imap.SeqSet{{Start: 1, Stop: 1}}, "Archive"); err == nil {
		t.Fatal("expected MOVE source delete database failure")
	}
	if len(writer.events) != 0 {
		t.Fatalf("MOVE wrote responses on failure: %v", writer.events)
	}
	if len(meta.rows) != 1 {
		t.Fatalf("failed MOVE left destination metadata: %+v", meta.rows)
	}
	if row := meta.rows[1]; row.Folder != "INBOX" || row.RelPath != original.RelPath {
		t.Fatalf("failed MOVE changed source metadata: %+v", row)
	}
	assertReadable(t, files.Store, email, original.RelPath)
	destFiles, err := filepath.Glob(filepath.Join(files.UserDir(email), ".Archive", "new", "*"))
	if err != nil || len(destFiles) != 0 {
		t.Fatalf("destination copy remains after rollback: %v err=%v", destFiles, err)
	}
	if meta.moveCalls != 0 {
		t.Fatalf("IMAP MOVE bypassed copy-based UID allocation: moveCalls=%d", meta.moveCalls)
	}

	if err := se.move(context.Background(), writer, imap.SeqSet{{Start: 1, Stop: 1}}, "Archive"); err != nil {
		t.Fatalf("retry MOVE failed: %v", err)
	}
	if len(writer.events) != 2 || writer.events[0] != "copy" || writer.events[1] != "expunge:1" {
		t.Fatalf("MOVE responses out of order: %v", writer.events)
	}
	var movedID int64
	for id, row := range meta.rows {
		if id != 1 {
			movedID = id
			if row.Folder != "Archive" {
				t.Fatalf("moved row has folder %q: %+v", row.Folder, row)
			}
			assertReadable(t, files.Store, email, row.RelPath)
		}
	}
	if movedID <= 1 || writer.copyData == nil ||
		!writer.copyData.SourceUIDs.Contains(imap.UID(1)) ||
		!writer.copyData.DestUIDs.Contains(imap.UID(movedID)) {
		t.Fatalf("COPYUID did not map source to new destination UID %d: %+v", movedID, writer.copyData)
	}
}

func TestMoveSourceDeleteFileFailureRollsBackDestination(t *testing.T) {
	se, meta, files, email := newIMAPTest(t, map[int64][]string{1: {}})
	original := meta.rows[1]
	files.failStageAt = 1
	writer := &recordingMoveWriter{}

	if err := se.move(context.Background(), writer, imap.SeqSet{{Start: 1, Stop: 1}}, "Archive"); err == nil {
		t.Fatal("expected MOVE source file failure")
	}
	if len(meta.rows) != 1 || len(writer.events) != 0 {
		t.Fatalf("failed file step changed metadata or responded: rows=%+v events=%v", meta.rows, writer.events)
	}
	if row := meta.rows[1]; row.Folder != "INBOX" || row.RelPath != original.RelPath {
		t.Fatalf("failed MOVE changed source metadata: %+v", row)
	}
	assertReadable(t, files.Store, email, original.RelPath)
	destFiles, err := filepath.Glob(filepath.Join(files.UserDir(email), ".Archive", "new", "*"))
	if err != nil || len(destFiles) != 0 {
		t.Fatalf("destination copy remains after rollback: %v err=%v", destFiles, err)
	}
}

func TestMovePurgeFailureReturnsErrorWithoutRollingBackDestination(t *testing.T) {
	se, meta, files, email := newIMAPTest(t, map[int64][]string{1: {}})
	original := meta.rows[1]
	files.failPurgeAt = 1
	writer := &recordingMoveWriter{}

	err := se.move(context.Background(), writer, imap.SeqSet{{Start: 1, Stop: 1}}, "Archive")
	if !errors.Is(err, mailstore.ErrDeleteCleanup) {
		t.Fatalf("expected ErrDeleteCleanup, got %v", err)
	}
	if len(writer.events) != 0 {
		t.Fatalf("MOVE wrote responses despite cleanup error: %v", writer.events)
	}
	if _, ok := meta.rows[1]; ok {
		t.Fatal("source row should be gone after source delete committed")
	}
	if _, ok := meta.rows[100]; !ok || meta.rows[100].Folder != "Archive" {
		t.Fatalf("destination row was rolled back after source commit: %+v", meta.rows)
	}
	assertReadable(t, files.Store, email, meta.rows[100].RelPath)
	if _, err := files.Store.Open(email, original.RelPath); !os.IsNotExist(err) {
		t.Fatalf("source path should be absent after staging, got %v", err)
	}
	staged, err := filepath.Glob(filepath.Join(files.UserDir(email), "tmp", ".mailgo-delete-*"))
	if err != nil || len(staged) != 1 {
		t.Fatalf("source staged orphan = %v, err=%v", staged, err)
	}
}

func TestMoveLaterFailurePreservesEarlierConsistencyAndRetryConverges(t *testing.T) {
	se, meta, files, email := newIMAPTest(t, map[int64][]string{1: {}, 2: {}})
	originalOne := meta.rows[1]
	meta.deleteFailAt = 2
	writer := &recordingMoveWriter{}

	if err := se.move(context.Background(), writer, imap.SeqSet{{Start: 1, Stop: 2}}, "Archive"); err == nil {
		t.Fatal("expected second MOVE database failure")
	}
	if len(writer.events) != 0 {
		t.Fatalf("failed multi-message MOVE wrote responses: %v", writer.events)
	}
	if _, ok := meta.rows[2]; ok {
		t.Fatal("completed first message still indexed in source")
	}
	if row := meta.rows[100]; row.Folder != "Archive" {
		t.Fatalf("completed first message missing from destination: %+v", row)
	} else {
		assertReadable(t, files.Store, email, row.RelPath)
	}
	if row := meta.rows[1]; row.Folder != "INBOX" || row.RelPath != originalOne.RelPath {
		t.Fatalf("failed second message source is inconsistent: %+v", row)
	}
	assertReadable(t, files.Store, email, originalOne.RelPath)
	if _, ok := meta.rows[101]; ok {
		t.Fatal("failed message destination row was not rolled back")
	}

	if err := se.move(context.Background(), writer, imap.SeqSet{{Start: 1, Stop: 2}}, "Archive"); err != nil {
		t.Fatalf("retry multi-message MOVE failed: %v", err)
	}
	if len(writer.events) != 2 || writer.events[0] != "copy" || writer.events[1] != "expunge:1" {
		t.Fatalf("retry MOVE responses = %v", writer.events)
	}
	if _, ok := meta.rows[1]; ok {
		t.Fatal("source message remains after retry MOVE")
	}
	for _, id := range []int64{100, 102} {
		row, ok := meta.rows[id]
		if !ok || row.Folder != "Archive" {
			t.Fatalf("destination message %d missing after retry: %+v", id, meta.rows)
		}
		assertReadable(t, files.Store, email, row.RelPath)
	}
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
