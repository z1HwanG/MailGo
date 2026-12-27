package webapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/z1HwanG/MailGo/internal/config"
	"github.com/z1HwanG/MailGo/internal/maildir"
	"github.com/z1HwanG/MailGo/internal/mailstore"
	"github.com/z1HwanG/MailGo/internal/store"
)

type webTestMetadata struct {
	rows         map[int64]store.MessageMeta
	updateFailAt int
	moveFailAt   int
	deleteFailAt int
	updateCalls  int
	moveCalls    int
	deleteCalls  int
}

func (m *webTestMetadata) ListFolderMessages(_ context.Context, owner, folder string) ([]store.MessageMeta, error) {
	var out []store.MessageMeta
	for _, row := range m.rows {
		if row.OwnerEmail == owner && row.Folder == folder {
			out = append(out, row)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (m *webTestMetadata) GetMessageByUID(_ context.Context, owner string, id int64) (store.MessageMeta, error) {
	row, ok := m.rows[id]
	if !ok || row.OwnerEmail != owner {
		return store.MessageMeta{}, store.ErrMessageNotFound
	}
	return row, nil
}

func (m *webTestMetadata) EnsureMailbox(_ context.Context, _, _ string) (uint32, error) {
	return 1, nil
}

func (m *webTestMetadata) InsertMessageAt(_ context.Context, owner, folder, relpath string, flags []string, size int64) (uint32, error) {
	var id int64 = 1
	for existing := range m.rows {
		if existing >= id {
			id = existing + 1
		}
	}
	if flags == nil {
		flags = []string{}
	}
	m.rows[id] = store.MessageMeta{
		ID: id, OwnerEmail: owner, Folder: folder, RelPath: relpath,
		Flags: append([]string{}, flags...), SizeBytes: size,
	}
	return uint32(id), nil
}

func (m *webTestMetadata) UpdateMessageRelAndFlagsIfPath(_ context.Context, owner string, id int64, newRel string, flags []string, expectedRel string) error {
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

func (m *webTestMetadata) MoveMessageRelIfPath(_ context.Context, owner string, id int64, folder, newRel, expectedFolder, expectedRel string) error {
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

func (m *webTestMetadata) DeleteMessageRow(_ context.Context, owner string, id int64, relpath string) error {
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

type webFaultFiles struct {
	*maildir.Store
	failSyncAt  int
	failMoveAt  int
	failStageAt int
	failPurgeAt int
	syncCalls   int
	moveCalls   int
	stageCalls  int
	purgeCalls  int
}

func (f *webFaultFiles) SyncFlags(owner, relpath string, flags []string, syncSeen bool) (string, error) {
	f.syncCalls++
	if f.failSyncAt == f.syncCalls {
		return "", errors.New("injected maildir flag failure")
	}
	return f.Store.SyncFlags(owner, relpath, flags, syncSeen)
}

func (f *webFaultFiles) MoveFile(owner, srcRel, dstFolder string) (string, error) {
	f.moveCalls++
	if f.failMoveAt == f.moveCalls {
		return "", errors.New("injected maildir move failure")
	}
	return f.Store.MoveFile(owner, srcRel, dstFolder)
}

func (f *webFaultFiles) StageRemove(owner, relpath string) (string, error) {
	f.stageCalls++
	if f.failStageAt == f.stageCalls {
		return "", errors.New("injected maildir remove failure")
	}
	return f.Store.StageRemove(owner, relpath)
}

func (f *webFaultFiles) Purge(owner, relpath string) error {
	f.purgeCalls++
	if f.failPurgeAt == f.purgeCalls {
		return errors.New("injected maildir purge failure")
	}
	return f.Store.Purge(owner, relpath)
}

type webTestFixture struct {
	handler http.Handler
	meta    *webTestMetadata
	files   *webFaultFiles
	email   string
}

func newWebTestFixture(t *testing.T, rows map[int64]struct {
	folder string
	flags  []string
}) *webTestFixture {
	t.Helper()
	const email = "alice@example.com"
	files := &webFaultFiles{Store: &maildir.Store{Root: t.TempDir()}}
	meta := &webTestMetadata{rows: map[int64]store.MessageMeta{}}
	ids := make([]int64, 0, len(rows))
	for id := range rows {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		spec := rows[id]
		folder := spec.folder
		if folder == "" {
			folder = "INBOX"
		}
		rel, _, err := files.Deliver(email, folder, strings.NewReader("Subject: hi\r\n\r\nhello"))
		if err != nil {
			t.Fatal(err)
		}
		meta.rows[id] = store.MessageMeta{
			ID: id, OwnerEmail: email, Folder: folder, RelPath: rel, Flags: spec.flags,
		}
	}
	server := &Server{
		cfg:      config.Config{AdminToken: "test-token"},
		mail:     files.Store,
		messages: mailstore.New(meta, files),
	}
	return &webTestFixture{handler: server.Handler(), meta: meta, files: files, email: email}
}

func (f *webTestFixture) request(t *testing.T, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer test-token")
	req.Header.Set("X-User-Email", f.email)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	f.handler.ServeHTTP(rec, req)
	return rec
}

func TestWebSingleFlagDatabaseFailureRestoresAndRetries(t *testing.T) {
	f := newWebTestFixture(t, map[int64]struct {
		folder string
		flags  []string
	}{1: {}})
	original := f.meta.rows[1]
	f.meta.updateFailAt = 1

	if rec := f.request(t, http.MethodPatch, "/api/messages/1", `{"seen":true}`); rec.Code != http.StatusInternalServerError {
		t.Fatalf("failed PATCH status = %d, body=%s", rec.Code, rec.Body.String())
	}
	if row := f.meta.rows[1]; row.RelPath != original.RelPath || len(row.Flags) != 0 {
		t.Fatalf("failed PATCH changed metadata: %+v", row)
	}
	assertReadable(t, f.files.Store, f.email, original.RelPath)
	if rec := f.request(t, http.MethodPatch, "/api/messages/1", `{"seen":true}`); rec.Code != http.StatusOK {
		t.Fatalf("PATCH retry status = %d, body=%s", rec.Code, rec.Body.String())
	}
	if f.meta.rows[1].RelPath == original.RelPath || !hasFlag(f.meta.rows[1].Flags, `\Seen`) {
		t.Fatalf("PATCH retry not persisted: %+v", f.meta.rows[1])
	}
}

func TestWebSingleFlagFileFailureLeavesDatabaseUntouched(t *testing.T) {
	f := newWebTestFixture(t, map[int64]struct {
		folder string
		flags  []string
	}{1: {}})
	f.files.failSyncAt = 1
	if rec := f.request(t, http.MethodPatch, "/api/messages/1", `{"flagged":true}`); rec.Code != http.StatusInternalServerError {
		t.Fatalf("file failure status = %d", rec.Code)
	}
	if f.meta.updateCalls != 0 {
		t.Fatalf("database update called %d times after file failure", f.meta.updateCalls)
	}
}

func TestWebBatchFlagDatabaseFailureIsRetryable(t *testing.T) {
	f := newWebTestFixture(t, map[int64]struct {
		folder string
		flags  []string
	}{1: {}, 2: {}})
	secondOriginal := f.meta.rows[2]
	f.meta.updateFailAt = 2

	if rec := f.request(t, http.MethodPost, "/api/messages/batch", `{"ids":[1,2],"action":"star"}`); rec.Code != http.StatusInternalServerError {
		t.Fatalf("failed batch status = %d, body=%s", rec.Code, rec.Body.String())
	}
	if !hasFlag(f.meta.rows[1].Flags, `\Flagged`) {
		t.Fatalf("first message not updated before failure: %+v", f.meta.rows[1])
	}
	if row := f.meta.rows[2]; row.RelPath != secondOriginal.RelPath || len(row.Flags) != 0 {
		t.Fatalf("second message inconsistent after failure: %+v", row)
	}
	assertReadable(t, f.files.Store, f.email, secondOriginal.RelPath)
	if rec := f.request(t, http.MethodPost, "/api/messages/batch", `{"ids":[1,2],"action":"star"}`); rec.Code != http.StatusOK {
		t.Fatalf("batch retry status = %d, body=%s", rec.Code, rec.Body.String())
	}
	for _, id := range []int64{1, 2} {
		if !hasFlag(f.meta.rows[id].Flags, `\Flagged`) {
			t.Fatalf("message %d missing flagged after retry", id)
		}
	}
}

func TestWebBatchFlagFileFailureIsRetryable(t *testing.T) {
	f := newWebTestFixture(t, map[int64]struct {
		folder string
		flags  []string
	}{1: {}, 2: {}})
	secondOriginal := f.meta.rows[2]
	f.files.failSyncAt = 2

	if rec := f.request(t, http.MethodPost, "/api/messages/batch", `{"ids":[1,2],"action":"read"}`); rec.Code != http.StatusInternalServerError {
		t.Fatalf("file failure batch status = %d", rec.Code)
	}
	if !hasFlag(f.meta.rows[1].Flags, `\Seen`) {
		t.Fatalf("first message not updated before file failure: %+v", f.meta.rows[1])
	}
	if row := f.meta.rows[2]; row.RelPath != secondOriginal.RelPath || len(row.Flags) != 0 {
		t.Fatalf("second message altered after file failure: %+v", row)
	}
	if rec := f.request(t, http.MethodPost, "/api/messages/batch", `{"ids":[1,2],"action":"read"}`); rec.Code != http.StatusOK {
		t.Fatalf("batch retry status = %d, body=%s", rec.Code, rec.Body.String())
	}
}

func TestWebMoveDatabaseFailureRestoresAndRetries(t *testing.T) {
	f := newWebTestFixture(t, map[int64]struct {
		folder string
		flags  []string
	}{1: {}})
	original := f.meta.rows[1]
	f.meta.moveFailAt = 1

	if rec := f.request(t, http.MethodPost, "/api/messages/1/move", `{"folder":"Archive"}`); rec.Code != http.StatusInternalServerError {
		t.Fatalf("failed move status = %d", rec.Code)
	}
	if row := f.meta.rows[1]; row.Folder != "INBOX" || row.RelPath != original.RelPath {
		t.Fatalf("failed move changed metadata: %+v", row)
	}
	assertReadable(t, f.files.Store, f.email, original.RelPath)
	if rec := f.request(t, http.MethodPost, "/api/messages/1/move", `{"folder":"Archive"}`); rec.Code != http.StatusOK {
		t.Fatalf("move retry status = %d, body=%s", rec.Code, rec.Body.String())
	}
	if f.meta.rows[1].Folder != "Archive" {
		t.Fatalf("move retry did not update folder: %+v", f.meta.rows[1])
	}
}

func TestWebBatchMoveFileFailureStopsAndRetryConverges(t *testing.T) {
	f := newWebTestFixture(t, map[int64]struct {
		folder string
		flags  []string
	}{1: {}, 2: {}})
	secondOriginal := f.meta.rows[2]
	f.files.failMoveAt = 2

	if rec := f.request(t, http.MethodPost, "/api/messages/batch", `{"ids":[1,2],"action":"move","value":"Archive"}`); rec.Code != http.StatusInternalServerError {
		t.Fatalf("failed batch move status = %d", rec.Code)
	}
	if f.meta.rows[1].Folder != "Archive" {
		t.Fatalf("first message not moved before failure: %+v", f.meta.rows[1])
	}
	if row := f.meta.rows[2]; row.Folder != "INBOX" || row.RelPath != secondOriginal.RelPath {
		t.Fatalf("second message inconsistent after file failure: %+v", row)
	}
	if rec := f.request(t, http.MethodPost, "/api/messages/batch", `{"ids":[1,2],"action":"move","value":"Archive"}`); rec.Code != http.StatusOK {
		t.Fatalf("batch move retry status = %d, body=%s", rec.Code, rec.Body.String())
	}
	if f.meta.rows[2].Folder != "Archive" {
		t.Fatalf("batch move retry left message in %q", f.meta.rows[2].Folder)
	}
}

func TestWebPermanentDeleteDatabaseFailureRestoresAndRetries(t *testing.T) {
	f := newWebTestFixture(t, map[int64]struct {
		folder string
		flags  []string
	}{1: {}})
	original := f.meta.rows[1]
	f.meta.deleteFailAt = 1

	if rec := f.request(t, http.MethodDelete, "/api/messages/1?permanent=1", ""); rec.Code != http.StatusInternalServerError {
		t.Fatalf("failed delete status = %d", rec.Code)
	}
	if _, ok := f.meta.rows[1]; !ok {
		t.Fatal("row removed despite delete failure")
	}
	assertReadable(t, f.files.Store, f.email, original.RelPath)
	if rec := f.request(t, http.MethodDelete, "/api/messages/1?permanent=1", ""); rec.Code != http.StatusOK {
		t.Fatalf("delete retry status = %d, body=%s", rec.Code, rec.Body.String())
	}
	if _, ok := f.meta.rows[1]; ok {
		t.Fatal("row still exists after delete retry")
	}
}

func TestWebPermanentDeleteFileFailureLeavesDatabaseUntouched(t *testing.T) {
	f := newWebTestFixture(t, map[int64]struct {
		folder string
		flags  []string
	}{1: {}})
	f.files.failStageAt = 1
	if rec := f.request(t, http.MethodDelete, "/api/messages/1?permanent=1", ""); rec.Code != http.StatusInternalServerError {
		t.Fatalf("file failure delete status = %d", rec.Code)
	}
	if f.meta.deleteCalls != 0 {
		t.Fatalf("database delete called %d times after file failure", f.meta.deleteCalls)
	}
	if rec := f.request(t, http.MethodDelete, "/api/messages/1?permanent=1", ""); rec.Code != http.StatusOK {
		t.Fatalf("delete retry status = %d, body=%s", rec.Code, rec.Body.String())
	}
}

func TestWebPermanentDeletePurgeFailureReturnsError(t *testing.T) {
	f := newWebTestFixture(t, map[int64]struct {
		folder string
		flags  []string
	}{1: {}})
	original := f.meta.rows[1]
	f.files.failPurgeAt = 1

	if rec := f.request(t, http.MethodDelete, "/api/messages/1?permanent=1", ""); rec.Code != http.StatusInternalServerError {
		t.Fatalf("purge failure delete status = %d, body=%s", rec.Code, rec.Body.String())
	}
	if _, ok := f.meta.rows[1]; ok {
		t.Fatal("index row should be removed before purge failure is reported")
	}
	if _, err := f.files.Store.Open(f.email, original.RelPath); err == nil {
		t.Fatal("message path should be absent after staging")
	}
	staged, err := filepath.Glob(filepath.Join(f.files.UserDir(f.email), "tmp", ".mailgo-delete-*"))
	if err != nil || len(staged) != 1 {
		t.Fatalf("staged orphan = %v, err=%v", staged, err)
	}
}

func TestWebBatchDeleteDatabaseFailureIsRetryable(t *testing.T) {
	f := newWebTestFixture(t, map[int64]struct {
		folder string
		flags  []string
	}{1: {folder: "Trash"}, 2: {folder: "Trash"}})
	secondOriginal := f.meta.rows[2]
	f.meta.deleteFailAt = 2

	if rec := f.request(t, http.MethodPost, "/api/messages/batch", `{"ids":[1,2],"action":"delete"}`); rec.Code != http.StatusInternalServerError {
		t.Fatalf("failed batch delete status = %d", rec.Code)
	}
	if _, ok := f.meta.rows[1]; ok {
		t.Fatal("first message not deleted before failure")
	}
	if _, ok := f.meta.rows[2]; !ok {
		t.Fatal("second message deleted despite failure")
	}
	assertReadable(t, f.files.Store, f.email, secondOriginal.RelPath)
	if rec := f.request(t, http.MethodPost, "/api/messages/batch", `{"ids":[1,2],"action":"delete"}`); rec.Code != http.StatusOK {
		t.Fatalf("batch delete retry status = %d, body=%s", rec.Code, rec.Body.String())
	}
	if _, ok := f.meta.rows[2]; ok {
		t.Fatal("second message still exists after retry")
	}
}

func TestIsMaildirTmpPath(t *testing.T) {
	for _, rel := range []string{"tmp/.mailgo-delete-1", ".Archive/tmp/.mailgo-delete-1", "INBOX/tmp/file"} {
		if !isMaildirTmpPath(rel) {
			t.Fatalf("expected tmp path %q to be skipped", rel)
		}
	}
	for _, rel := range []string{"new/msg-tmp", "cur/msg:2,S"} {
		if isMaildirTmpPath(rel) {
			t.Fatalf("non-tmp path %q was skipped", rel)
		}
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
