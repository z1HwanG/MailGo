package backup

import (
	"archive/zip"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type fakeExporter struct{}

func (fakeExporter) ExportCoreTables(ctx context.Context) (map[string][]map[string]any, error) {
	return map[string][]map[string]any{"users": {{"email": "alice@example.com"}}}, nil
}

func TestScheduleFromSettingsPreservesDefaultsAndOverrides(t *testing.T) {
	fallback := Schedule{Interval: 24 * time.Hour, Keep: 7}
	got := ScheduleFromSettings(nil, fallback)
	if got != fallback {
		t.Fatalf("missing settings = %+v, want %+v", got, fallback)
	}
	got = ScheduleFromSettings(map[string]string{
		SettingInterval: "30m",
		SettingKeep:     "0",
	}, fallback)
	if got.Interval != 30*time.Minute || got.Keep != 0 {
		t.Fatalf("overridden settings = %+v", got)
	}
	got = ScheduleFromSettings(map[string]string{
		SettingInterval: "not-a-duration",
		SettingKeep:     "-1",
	}, fallback)
	if got != fallback {
		t.Fatalf("invalid settings = %+v, want fallback %+v", got, fallback)
	}
}

func TestCreateListVerify(t *testing.T) {
	mailDir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(mailDir, "alice"), 0o700)
	_ = os.WriteFile(filepath.Join(mailDir, "alice", "msg.eml"), []byte("Subject: test\r\n\r\nhi"), 0o600)
	svc := &Service{Dir: t.TempDir(), Maildir: mailDir, Export: fakeExporter{}}
	info, err := svc.Create(context.Background())
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	list, err := svc.List()
	if err != nil || len(list) != 1 || list[0].Name != info.Name {
		t.Fatalf("list mismatch: %v %v", list, err)
	}
	m, err := svc.Verify(info.Name)
	if err != nil || len(m.Files) != 3 {
		t.Fatalf("verify: %v files=%d", err, len(m.Files))
	}
	if _, ok := m.Files[RuntimeConfigEntry]; !ok {
		t.Fatalf("manifest missing %s: %v", RuntimeConfigEntry, m.Files)
	}
}

func TestPruneKeepsNewest(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	names := []string{
		"backup-20260101-000000.zip",
		"backup-20260102-000000.zip",
		"backup-20260103-000000.zip",
		"backup-20260104-000000.zip",
	}
	for i, name := range names {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		mod := now.Add(time.Duration(i) * time.Hour)
		if err := os.Chtimes(path, mod, mod); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("keep me"), 0o600); err != nil {
		t.Fatal(err)
	}
	svc := &Service{Dir: dir}
	removed, err := svc.Prune(2)
	if err != nil {
		t.Fatalf("prune: %v", err)
	}
	if len(removed) != 2 {
		t.Fatalf("expected 2 removed, got %v", removed)
	}
	for _, keep := range names[2:] {
		if _, err := os.Stat(filepath.Join(dir, keep)); err != nil {
			t.Fatalf("newest backup %s should remain: %v", keep, err)
		}
	}
	for _, gone := range names[:2] {
		if _, err := os.Stat(filepath.Join(dir, gone)); !os.IsNotExist(err) {
			t.Fatalf("old backup %s should be removed", gone)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "notes.txt")); err != nil {
		t.Fatalf("unrelated file should remain: %v", err)
	}
}

func TestSchedulerCreatesAndPrunes(t *testing.T) {
	mailDir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(mailDir, "alice"), 0o700)
	_ = os.WriteFile(filepath.Join(mailDir, "alice", "msg.eml"), []byte("Subject: test\r\n\r\nhi"), 0o600)
	svc := &Service{Dir: t.TempDir(), Maildir: mailDir, Export: fakeExporter{}}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		svc.RunScheduler(ctx, func(context.Context) (Schedule, error) {
			return Schedule{Interval: 25 * time.Millisecond, Keep: 2}, nil
		})
	}()
	var stopOnce sync.Once
	stop := func() {
		stopOnce.Do(func() {
			cancel()
			<-done
		})
	}
	defer stop()

	deadline := time.Now().Add(30 * time.Second)
	for {
		items, err := svc.List()
		if err == nil && len(items) >= 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("scheduler did not create backups in time: %v", err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(120 * time.Millisecond)
	stop()
	items, err := svc.List()
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(items) == 0 || len(items) > 2 {
		t.Fatalf("expected 1-2 retained backups, got %d", len(items))
	}
}

type countingExporter struct {
	calls atomic.Int64
}

func (e *countingExporter) ExportCoreTables(context.Context) (map[string][]map[string]any, error) {
	e.calls.Add(1)
	return map[string][]map[string]any{"users": {{"email": "alice@example.com"}}}, nil
}

func TestSchedulerAppliesUpdatedSchedule(t *testing.T) {
	mailDir := t.TempDir()
	svc := &Service{Dir: t.TempDir(), Maildir: mailDir, Export: &countingExporter{}}
	exporter := svc.Export.(*countingExporter)
	var mu sync.Mutex
	schedule := Schedule{Interval: time.Hour, Keep: 5}
	provider := func(context.Context) (Schedule, error) {
		mu.Lock()
		defer mu.Unlock()
		return schedule, nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		svc.RunScheduler(ctx, provider)
	}()
	var stopOnce sync.Once
	stop := func() {
		stopOnce.Do(func() {
			cancel()
			<-done
		})
	}
	defer stop()

	deadline := time.Now().Add(30 * time.Second)
	for exporter.calls.Load() < 1 {
		if time.Now().After(deadline) {
			t.Fatal("initial backup did not run")
		}
		time.Sleep(10 * time.Millisecond)
	}
	mu.Lock()
	schedule = Schedule{Interval: 25 * time.Millisecond, Keep: 1}
	mu.Unlock()
	svc.NotifyScheduleChanged()

	deadline = time.Now().Add(30 * time.Second)
	for exporter.calls.Load() < 3 {
		if time.Now().After(deadline) {
			t.Fatal("updated interval did not trigger backups")
		}
		time.Sleep(10 * time.Millisecond)
	}
	deadline = time.Now().Add(30 * time.Second)
	for {
		items, err := svc.List()
		if err == nil && len(items) == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("updated retention did not prune backups: %v %v", items, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	stop()
}

func TestRestoreMaildirStreamsFiles(t *testing.T) {
	mailDir := t.TempDir()
	msgPath := filepath.Join(mailDir, "alice@example.com", "INBOX", "cur", "msg.eml")
	if err := os.MkdirAll(filepath.Dir(msgPath), 0o700); err != nil {
		t.Fatal(err)
	}
	want := []byte("Subject: restored\r\n\r\nhello")
	if err := os.WriteFile(msgPath, want, 0o600); err != nil {
		t.Fatal(err)
	}
	svc := &Service{Dir: t.TempDir(), Maildir: mailDir, Export: fakeExporter{}}
	info, err := svc.Create(context.Background())
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	restoreRoot := t.TempDir()
	dest := filepath.Join(restoreRoot, "alice@example.com", "INBOX", "cur", "msg.eml")
	if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dest, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}

	stats, err := svc.RestoreMaildir(info.Name, restoreRoot)
	if err != nil {
		t.Fatalf("restore: %v", err)
	}
	if stats.FilesRestored != 1 || stats.FilesFailed != 0 || stats.BytesRestored != int64(len(want)) {
		t.Fatalf("unexpected stats: %+v", stats)
	}
	wantPath := "alice@example.com/INBOX/cur/msg.eml"
	if len(stats.RestoredPaths) != 1 || stats.RestoredPaths[0] != wantPath {
		t.Fatalf("RestoredPaths = %v, want [%s]", stats.RestoredPaths, wantPath)
	}
	got, err := os.ReadFile(dest)
	if err != nil || string(got) != string(want) {
		t.Fatalf("restored content = %q, %v", got, err)
	}
	rows, err := svc.ReadCoreRows(info.Name)
	if err != nil || len(rows["users"]) != 1 {
		t.Fatalf("core rows = %v, %v", rows, err)
	}
}

func TestRestoreMaildirRejectsTraversalWithoutPartialRestore(t *testing.T) {
	backupDir := t.TempDir()
	archivePath := filepath.Join(backupDir, "unsafe.zip")
	writeTestArchive(t, archivePath, []zipEntry{
		{name: "maildir/alice@example.com/INBOX/cur/good.eml", content: "good"},
		{name: "maildir/../escape.txt", content: "bad"},
	})
	parent := t.TempDir()
	dest := filepath.Join(parent, "maildir")
	svc := &Service{Dir: backupDir}
	stats, err := svc.RestoreMaildir("unsafe.zip", dest)
	if err == nil || !strings.Contains(err.Error(), "invalid restore path") {
		t.Fatalf("expected invalid path error, got %v", err)
	}
	if stats.FilesRestored != 0 || stats.FilesFailed != 0 {
		t.Fatalf("unsafe archive must not restore any files: %+v", stats)
	}
	if _, err := os.Stat(filepath.Join(parent, "escape.txt")); !os.IsNotExist(err) {
		t.Fatalf("path traversal wrote outside restore root: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dest, "alice@example.com", "INBOX", "cur", "good.eml")); !os.IsNotExist(err) {
		t.Fatalf("safe file should not be restored before validation completes: %v", err)
	}
	assertNoRestoreStaging(t, dest)

	// A failed restore must be retryable: a valid archive restores cleanly into the same dest.
	validPath := filepath.Join(backupDir, "valid.zip")
	writeTestArchive(t, validPath, []zipEntry{
		{name: "maildir/alice@example.com/INBOX/cur/good.eml", content: "good"},
	})
	stats, err = svc.RestoreMaildir("valid.zip", dest)
	if err != nil || stats.FilesRestored != 1 {
		t.Fatalf("retry restore failed: stats=%+v err=%v", stats, err)
	}
	got, err := os.ReadFile(filepath.Join(dest, "alice@example.com", "INBOX", "cur", "good.eml"))
	if err != nil || string(got) != "good" {
		t.Fatalf("retry did not restore file: %q, %v", got, err)
	}
}

type zipEntry struct {
	name    string
	content string
}

func writeTestArchive(t *testing.T, archivePath string, entries []zipEntry) {
	t.Helper()
	f, err := os.Create(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for _, entry := range entries {
		w, err := zw.Create(entry.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(entry.content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func assertNoRestoreStaging(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return
		}
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), restoreStagingPrefix) {
			t.Fatalf("leftover restore staging directory: %s", entry.Name())
		}
	}
}

func TestCreateSkipsMaildirTmpAndTransientFiles(t *testing.T) {
	mailDir := t.TempDir()
	writeMaildirFile(t, mailDir, "alice@example.com/INBOX/cur/msg.eml", "Subject: keep\r\n\r\nbody")
	writeMaildirFile(t, mailDir, "alice@example.com/INBOX/tmp/partial.eml", "in progress")
	writeMaildirFile(t, mailDir, "alice@example.com/tmp/partial.eml", "in progress")
	writeMaildirFile(t, mailDir, ".restore-staging-old/INBOX/cur/msg.eml", "staged")
	writeMaildirFile(t, mailDir, "alice@example.com/INBOX/cur/.restore-123", "staged")
	svc := &Service{Dir: t.TempDir(), Maildir: mailDir, Export: fakeExporter{}}
	info, err := svc.Create(context.Background())
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	m, err := svc.Verify(info.Name)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if len(m.Files) != 3 {
		t.Fatalf("manifest files = %v, want cur message, core.json, and config/runtime.json", m.Files)
	}
	if _, ok := m.Files["maildir/alice@example.com/INBOX/cur/msg.eml"]; !ok {
		t.Fatalf("missing live message in manifest: %v", m.Files)
	}
	for name := range m.Files {
		if strings.Contains(name, "/tmp/") || strings.Contains(name, ".restore-") {
			t.Fatalf("transient entry leaked into backup: %s", name)
		}
	}
}

func writeMaildirFile(t *testing.T, root, rel, content string) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

type cancelingExporter struct {
	cancel context.CancelFunc
}

func (e cancelingExporter) ExportCoreTables(context.Context) (map[string][]map[string]any, error) {
	e.cancel()
	return map[string][]map[string]any{"users": {}}, nil
}

func TestCreateCancellationCleansPartialArchive(t *testing.T) {
	mailDir := t.TempDir()
	writeMaildirFile(t, mailDir, "alice@example.com/INBOX/cur/msg.eml", "Subject: cancel\r\n\r\nbody")
	backupDir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	svc := &Service{Dir: backupDir, Maildir: mailDir, Export: cancelingExporter{cancel: cancel}}
	if _, err := svc.Create(ctx); err == nil || !strings.Contains(err.Error(), "context canceled") {
		t.Fatalf("canceled create error = %v, want context canceled", err)
	}
	entries, err := os.ReadDir(backupDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("canceled backup left files behind: %v", entries)
	}

	alreadyCanceled, stop := context.WithCancel(context.Background())
	stop()
	if _, err := svc.Create(alreadyCanceled); err == nil || !strings.Contains(err.Error(), "context canceled") {
		t.Fatalf("pre-canceled create error = %v", err)
	}

	encryptedDir := t.TempDir()
	encCtx, encCancel := context.WithCancel(context.Background())
	encSvc := &Service{
		Dir: encryptedDir, Maildir: mailDir, Export: cancelingExporter{cancel: encCancel},
		EncryptionKey: "correct horse battery staple backup key",
	}
	if _, err := encSvc.Create(encCtx); err == nil || !strings.Contains(err.Error(), "context canceled") {
		t.Fatalf("canceled encrypted create error = %v", err)
	}
	if entries, err := os.ReadDir(encryptedDir); err != nil || len(entries) != 0 {
		t.Fatalf("canceled encrypted backup left files behind: %v, %v", entries, err)
	}
}

type overlapExporter struct {
	active    atomic.Int64
	maxActive atomic.Int64
}

func (e *overlapExporter) ExportCoreTables(ctx context.Context) (map[string][]map[string]any, error) {
	current := e.active.Add(1)
	for {
		max := e.maxActive.Load()
		if current <= max || e.maxActive.CompareAndSwap(max, current) {
			break
		}
	}
	time.Sleep(20 * time.Millisecond)
	e.active.Add(-1)
	return map[string][]map[string]any{"users": {}}, nil
}

func TestCreateSerializesConcurrentBackupsWithUniqueNames(t *testing.T) {
	mailDir := t.TempDir()
	writeMaildirFile(t, mailDir, "alice@example.com/INBOX/cur/msg.eml", "Subject: parallel\r\n\r\nbody")
	exporter := &overlapExporter{}
	svc := &Service{Dir: t.TempDir(), Maildir: mailDir, Export: exporter}

	const workers = 4
	var wg sync.WaitGroup
	names := make(chan string, workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			info, err := svc.Create(context.Background())
			if err != nil {
				errs <- err
				return
			}
			names <- info.Name
		}()
	}
	wg.Wait()
	close(names)
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent create: %v", err)
	}
	if got := exporter.maxActive.Load(); got != 1 {
		t.Fatalf("concurrent backups overlapped: max active = %d, want 1", got)
	}
	unique := make(map[string]bool)
	for name := range names {
		if unique[name] {
			t.Fatalf("duplicate backup name %s", name)
		}
		unique[name] = true
	}
	if len(unique) != workers {
		t.Fatalf("created %d unique backups, want %d", len(unique), workers)
	}
	for name := range unique {
		if _, err := svc.Verify(name); err != nil {
			t.Fatalf("verify %s: %v", name, err)
		}
	}
}

func TestWalkMaildirSkipsVanishingFilesAndTmp(t *testing.T) {
	mailDir := t.TempDir()
	writeMaildirFile(t, mailDir, "alice@example.com/INBOX/cur/one.eml", "one")
	writeMaildirFile(t, mailDir, "alice@example.com/INBOX/cur/two.eml", "two")
	writeMaildirFile(t, mailDir, "alice@example.com/INBOX/cur/three.eml", "three")
	writeMaildirFile(t, mailDir, "alice@example.com/INBOX/tmp/partial.eml", "partial")

	var visited []string
	skipped := 0
	zw := zip.NewWriter(io.Discard)
	defer zw.Close()
	err := walkMaildirFiles(context.Background(), mailDir, func(rel, path string) error {
		visited = append(visited, rel)
		switch rel {
		case "alice@example.com/INBOX/cur/one.eml":
			// Simulate a concurrent flag rename removing the next entry before Walk stats it.
			if err := os.Remove(filepath.Join(mailDir, "alice@example.com", "INBOX", "cur", "two.eml")); err != nil {
				return err
			}
		case "alice@example.com/INBOX/cur/three.eml":
			// Simulate a file vanishing between Walk's stat and our open.
			if err := os.Remove(path); err != nil {
				return err
			}
		}
		_, ok, err := addMaildirFile(context.Background(), zw, "maildir/"+rel, path)
		if err != nil {
			return err
		}
		if !ok {
			skipped++
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk: %v", err)
	}
	if skipped != 1 {
		t.Fatalf("skipped vanished files = %d, want 1", skipped)
	}
	want := []string{
		"alice@example.com/INBOX/cur/one.eml",
		"alice@example.com/INBOX/cur/three.eml",
	}
	if strings.Join(visited, ",") != strings.Join(want, ",") {
		t.Fatalf("visited = %v, want %v", visited, want)
	}

	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if err := walkMaildirFiles(canceled, mailDir, func(string, string) error { return nil }); err == nil {
		t.Fatal("canceled walk should return an error")
	}
}

func TestStageRestoreLeavesLiveMaildirUntouchedUntilCommit(t *testing.T) {
	mailDir := t.TempDir()
	msgRel := "alice@example.com/INBOX/cur/msg.eml"
	writeMaildirFile(t, mailDir, msgRel, "Subject: old\r\n\r\n0000")
	svc := &Service{Dir: t.TempDir(), Maildir: mailDir, Export: fakeExporter{}}
	info, err := svc.Create(context.Background())
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	newContent := "Subject: new\r\n\r\n1111"
	writeMaildirFile(t, mailDir, msgRel, newContent)

	stage, err := svc.StageRestore(context.Background(), info.Name, mailDir)
	if err != nil {
		t.Fatalf("stage: %v", err)
	}
	defer stage.Close()
	livePath := filepath.Join(mailDir, filepath.FromSlash(msgRel))
	got, err := os.ReadFile(livePath)
	if err != nil || string(got) != newContent {
		t.Fatalf("live file changed before commit: %q, %v", got, err)
	}
	if len(stage.Stats.RestoredPaths) != 1 || stage.Stats.RestoredPaths[0] != msgRel {
		t.Fatalf("staged paths = %v", stage.Stats.RestoredPaths)
	}

	// A backup taken while a restore is staged must ignore the staging directory.
	during, err := svc.Create(context.Background())
	if err != nil {
		t.Fatalf("create during staging: %v", err)
	}
	manifest, err := svc.Verify(during.Name)
	if err != nil {
		t.Fatalf("verify during staging: %v", err)
	}
	for name := range manifest.Files {
		if strings.Contains(name, restoreStagingPrefix) {
			t.Fatalf("backup captured restore staging file: %s", name)
		}
	}

	stats, err := stage.Commit(context.Background())
	if err != nil {
		t.Fatalf("commit: %v", err)
	}
	if stats.FilesRestored != 1 || stats.FilesFailed != 0 {
		t.Fatalf("commit stats = %+v", stats)
	}
	got, err = os.ReadFile(livePath)
	if err != nil || string(got) != "Subject: old\r\n\r\n0000" {
		t.Fatalf("restored content = %q, %v", got, err)
	}
	if err := stage.Close(); err != nil {
		t.Fatalf("close stage: %v", err)
	}
	assertNoRestoreStaging(t, mailDir)
}

func TestRestoreMaildirSkipsTransientEntries(t *testing.T) {
	backupDir := t.TempDir()
	writeTestArchive(t, filepath.Join(backupDir, "old.zip"), []zipEntry{
		{name: "maildir/alice@example.com/INBOX/tmp/partial.eml", content: "partial"},
		{name: "maildir/alice@example.com/INBOX/cur/msg.eml", content: "live"},
	})
	dest := t.TempDir()
	svc := &Service{Dir: backupDir}
	stats, err := svc.RestoreMaildir("old.zip", dest)
	if err != nil {
		t.Fatalf("restore: %v", err)
	}
	if stats.FilesRestored != 1 || len(stats.RestoredPaths) != 1 {
		t.Fatalf("stats = %+v", stats)
	}
	if _, err := os.Stat(filepath.Join(dest, "alice@example.com", "INBOX", "tmp", "partial.eml")); !os.IsNotExist(err) {
		t.Fatalf("tmp entry should not be restored: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(dest, "alice@example.com", "INBOX", "cur", "msg.eml"))
	if err != nil || string(got) != "live" {
		t.Fatalf("live file not restored: %q, %v", got, err)
	}
}

func TestRestoreMaildirCommitFailureCanRetry(t *testing.T) {
	backupDir := t.TempDir()
	writeTestArchive(t, filepath.Join(backupDir, "good.zip"), []zipEntry{
		{name: "maildir/alice@example.com/INBOX/cur/msg.eml", content: "restored"},
	})
	dest := t.TempDir()
	blockedPath := filepath.Join(dest, "alice@example.com", "INBOX", "cur", "msg.eml")
	if err := os.MkdirAll(blockedPath, 0o700); err != nil {
		t.Fatal(err)
	}
	svc := &Service{Dir: backupDir}
	stats, err := svc.RestoreMaildir("good.zip", dest)
	if err == nil || stats.FilesRestored != 0 || stats.FilesFailed != 1 {
		t.Fatalf("blocked commit: stats=%+v err=%v", stats, err)
	}
	assertNoRestoreStaging(t, dest)

	if err := os.RemoveAll(blockedPath); err != nil {
		t.Fatal(err)
	}
	stats, err = svc.RestoreMaildir("good.zip", dest)
	if err != nil || stats.FilesRestored != 1 || stats.FilesFailed != 0 {
		t.Fatalf("retry commit: stats=%+v err=%v", stats, err)
	}
	got, err := os.ReadFile(blockedPath)
	if err != nil || string(got) != "restored" {
		t.Fatalf("retry content = %q, %v", got, err)
	}
}

func TestCreateFailsWhenMaildirRootMissing(t *testing.T) {
	backupDir := t.TempDir()
	svc := &Service{Dir: backupDir, Maildir: filepath.Join(t.TempDir(), "missing"), Export: fakeExporter{}}
	if _, err := svc.Create(context.Background()); err == nil {
		t.Fatal("create should fail when the Maildir root is missing")
	}
	entries, err := os.ReadDir(backupDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("failed backup left files behind: %v", entries)
	}
}

func TestVerifyRejectsMissingAndUnexpectedEntries(t *testing.T) {
	mailDir := t.TempDir()
	msgPath := filepath.Join(mailDir, "alice@example.com", "INBOX", "cur", "msg.eml")
	if err := os.MkdirAll(filepath.Dir(msgPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(msgPath, []byte("Subject: verify\r\n\r\nbody"), 0o600); err != nil {
		t.Fatal(err)
	}
	svc := &Service{Dir: t.TempDir(), Maildir: mailDir, Export: fakeExporter{}}
	original, err := svc.Create(context.Background())
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	cases := []struct {
		name     string
		skip     string
		extra    string
		wantText string
	}{
		{name: "missing-mail.zip", skip: "maildir/alice@example.com/INBOX/cur/msg.eml", wantText: "archive missing"},
		{name: "missing-core.zip", skip: "database/core.json", wantText: "archive missing"},
		{name: "extra-entry.zip", extra: "maildir/alice@example.com/INBOX/cur/extra.eml", wantText: "unexpected archive entry"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rewriteArchive(t, filepath.Join(svc.Dir, original.Name), filepath.Join(svc.Dir, tc.name), tc.skip, tc.extra)
			if _, err := svc.Verify(tc.name); err == nil || !strings.Contains(err.Error(), tc.wantText) {
				t.Fatalf("Verify(%s) error = %v, want text %q", tc.name, err, tc.wantText)
			}
		})
	}
}

func rewriteArchive(t *testing.T, srcPath, destPath, skip, extra string) {
	t.Helper()
	src, err := zip.OpenReader(srcPath)
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	dest, err := os.Create(destPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(dest)
	for _, entry := range src.File {
		if entry.Name == skip {
			continue
		}
		rc, err := entry.Open()
		if err != nil {
			t.Fatal(err)
		}
		w, err := zw.Create(entry.Name)
		if err != nil {
			rc.Close()
			t.Fatal(err)
		}
		if _, err := io.Copy(w, rc); err != nil {
			rc.Close()
			t.Fatal(err)
		}
		if err := rc.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if extra != "" {
		w, err := zw.Create(extra)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte("unexpected")); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := dest.Close(); err != nil {
		t.Fatal(err)
	}
}
