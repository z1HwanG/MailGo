package backup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type opsTestExporter struct{ exportErr error }

var opsTestExportMu sync.RWMutex

func (e *opsTestExporter) setExportError(err error) {
	opsTestExportMu.Lock()
	defer opsTestExportMu.Unlock()
	e.exportErr = err
}

func (e *opsTestExporter) ExportCoreTables(context.Context) (map[string][]map[string]any, error) {
	opsTestExportMu.RLock()
	defer opsTestExportMu.RUnlock()
	if e.exportErr != nil {
		return nil, e.exportErr
	}
	return map[string][]map[string]any{"users": {{"email": "alice@example.com"}}}, nil
}

func TestBackupOpsStatusPersistsAcrossRestartAndUsesSidecars(t *testing.T) {
	mailDir := t.TempDir()
	writeMaildirFile(t, mailDir, "alice@example.com/INBOX/cur/msg.eml", "Subject: ops\r\n\r\nbody")
	svc := &Service{Dir: t.TempDir(), Maildir: mailDir, Export: &opsTestExporter{}, AllowPlaintext: true}

	st0, err := svc.OpsStatus(context.Background())
	if err != nil || st0.LastRunState != "" {
		t.Fatalf("initial status should be unknown: %+v err=%v", st0, err)
	}
	if _, err := svc.create(context.Background(), "scheduled"); err != nil {
		t.Fatal(err)
	}
	restarted := &Service{Dir: svc.Dir, Maildir: mailDir, Export: &opsTestExporter{}}
	st, err := restarted.OpsStatus(context.Background())
	if err != nil || st.LastRunTrigger != "scheduled" || st.LastRunState != OpsRunSuccess ||
		st.LastSuccessAt == nil || st.LastUploadState != OpsUploadDisabled {
		t.Fatalf("scheduled status after restart = %+v err=%v", st, err)
	}

	secretErr := errors.New("raw secret /abs/path/alice@example.com token=topsecret")
	failedSvc := &Service{Dir: svc.Dir, Maildir: mailDir, Export: &opsTestExporter{exportErr: secretErr}, AllowPlaintext: true}
	if _, err := failedSvc.Create(context.Background()); err == nil {
		t.Fatal("expected manual failure")
	}
	restarted2 := &Service{Dir: svc.Dir, Maildir: mailDir, Export: &opsTestExporter{}}
	st2, err := restarted2.OpsStatus(context.Background())
	if err != nil || st2.LastRunState != OpsRunFailed || st2.LastRunTrigger != "manual" || st2.LastSuccessAt == nil {
		t.Fatalf("failed status after restart = %+v err=%v", st2, err)
	}
	if !st2.LastSuccessAt.Equal(*st.LastSuccessAt) {
		t.Fatalf("last success time changed on failed run: %v vs %v", st2.LastSuccessAt, st.LastSuccessAt)
	}
	rawStatus, err := os.ReadFile(svc.opsStatusPath())
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{secretErr.Error(), "topsecret", "/abs/path"} {
		if strings.Contains(string(rawStatus), forbidden) {
			t.Fatalf("persisted status leaked %q: %s", forbidden, rawStatus)
		}
	}

	now := time.Now().UTC()
	uploadStates := []struct {
		st   UploadStatus
		want string
	}{
		{UploadStatus{State: UploadStateSuccess, FinishedAt: &now}, OpsUploadSuccess},
		{UploadStatus{State: UploadStateFailed, Error: "upload hook exited 3", FinishedAt: &now}, OpsUploadFailed},
		{UploadStatus{State: UploadStateFailed, Error: "upload hook timed out", FinishedAt: &now}, OpsUploadTimeout},
		{UploadStatus{State: UploadStateDisabled, FinishedAt: &now}, OpsUploadDisabled},
	}
	svcLastArchive := st2.LastArchive
	for _, tc := range uploadStates {
		if err := svc.writeUploadStatus(svcLastArchive, tc.st); err != nil {
			t.Fatal(err)
		}
		got, err := (&Service{Dir: svc.Dir, Maildir: mailDir, Export: &opsTestExporter{}, UploadCommand: "/configured/hook"}).OpsStatus(context.Background())
		if err != nil || got.LastUploadState != tc.want {
			t.Fatalf("sidecar %+v -> OpsStatus %+v err=%v, want %s", tc.st, got, err, tc.want)
		}
	}
	if err := os.Remove(svc.uploadStatusPath(svcLastArchive)); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(svc.Dir, svcLastArchive)); err != nil {
		t.Fatal(err)
	}
	afterPrune, err := restarted2.OpsStatus(context.Background())
	if err != nil || afterPrune.LastUploadState != st2.LastUploadState {
		t.Fatalf("status after archive/sidecar removal = %+v err=%v, want upload %s", afterPrune, err, st2.LastUploadState)
	}
}

func TestBackupOpsStatusTimeoutPersistsAndMonitoringFailureDoesNotBreakBackup(t *testing.T) {
	mailDir := t.TempDir()
	writeMaildirFile(t, mailDir, "alice@example.com/INBOX/cur/msg.eml", "Subject: upload ops\r\n\r\nbody")
	svc := &Service{
		Dir: t.TempDir(), Maildir: mailDir, Export: &opsTestExporter{}, AllowPlaintext: true,
		UploadCommand: uploadHelperCommand(t), UploadTimeout: 100 * time.Millisecond,
		uploadEnv: uploadHelperEnv("sleep"),
	}
	info, err := svc.Create(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Verify(info.Name); err != nil {
		t.Fatalf("local archive must survive upload timeout: %v", err)
	}
	if err := os.Remove(svc.uploadStatusPath(info.Name)); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(svc.Dir, info.Name)); err != nil {
		t.Fatal(err)
	}
	st, err := (&Service{Dir: svc.Dir, Maildir: mailDir, Export: &opsTestExporter{}}).OpsStatus(context.Background())
	if err != nil || st.LastRunState != OpsRunSuccess || st.LastUploadState != OpsUploadTimeout {
		t.Fatalf("persisted timeout after restart/prune = %+v err=%v", st, err)
	}

	svc2 := &Service{Dir: t.TempDir(), Maildir: mailDir, Export: &opsTestExporter{}, AllowPlaintext: true}
	if err := os.Mkdir(svc2.opsStatusPath(), 0o700); err != nil {
		t.Fatal(err)
	}
	okInfo, err := svc2.Create(context.Background())
	if err != nil {
		t.Fatalf("status persistence failure broke backup: %v", err)
	}
	if _, err := svc2.Verify(okInfo.Name); err != nil {
		t.Fatalf("archive after status persistence failure invalid: %v", err)
	}
}

func TestRunSchedulerRecordsScheduledTrigger(t *testing.T) {
	mailDir := t.TempDir()
	writeMaildirFile(t, mailDir, "alice@example.com/INBOX/cur/msg.eml", "Subject: scheduler ops\r\n\r\nbody")
	svc := &Service{Dir: t.TempDir(), Maildir: mailDir, Export: &opsTestExporter{}, AllowPlaintext: true}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		svc.RunScheduler(ctx, func(context.Context) (Schedule, error) {
			return Schedule{Interval: time.Hour, Keep: 1}, nil
		})
	}()
	defer func() { cancel(); <-done }()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		st, err := svc.OpsStatus(context.Background())
		if err == nil && st.LastRunTrigger == "scheduled" && st.LastRunState == OpsRunSuccess {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("scheduler did not persist scheduled trigger/success summary")
}

func assertOnlyOpsStatusSidecar(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() != opsBackupStatusFilename {
			t.Fatalf("unexpected leftover entry %s in %s", e.Name(), dir)
		}
	}
}

func TestSlowUploadDoesNotOverwriteNewerBackupState(t *testing.T) {
	cases := []struct {
		name       string
		bLocalFail bool
		bUpload    string
		aResult    string
		wantUpload string
	}{
		{"new failure then slow A upload success", true, "ok", "ok", OpsUploadSuccess},
		{"new failure then slow A upload failure", true, "ok", "fail", OpsUploadFailed},
		{"new upload success then slow A failure", false, "ok", "fail", OpsUploadSuccess},
		{"new upload failure then slow A success", false, "fail", "ok", OpsUploadFailed},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mailDir := t.TempDir()
			writeMaildirFile(t, mailDir, "alice@example.com/INBOX/cur/msg.eml", "Subject: race\r\n\r\nbody")
			exporter := &opsTestExporter{}
			dir := t.TempDir()
			helper := uploadHelperCommand(t)
			ctlDir := t.TempDir()
			startPath := filepath.Join(ctlDir, "a-started")
			releasePath := filepath.Join(ctlDir, "release-a")
			lockPath := filepath.Join(ctlDir, "a-lock")
			env := append(uploadHelperEnv("ops_race"),
				"BACKUP_UPLOAD_HELPER_LOCK="+lockPath,
				"BACKUP_UPLOAD_HELPER_START="+startPath,
				"BACKUP_UPLOAD_HELPER_RELEASE="+releasePath,
				"BACKUP_UPLOAD_HELPER_A_RESULT="+tc.aResult,
				"BACKUP_UPLOAD_HELPER_B_MODE="+tc.bUpload,
			)
			svc := &Service{
				Dir: dir, Maildir: mailDir, Export: exporter, AllowPlaintext: true,
				UploadCommand: helper, UploadTimeout: 20 * time.Second, uploadEnv: env,
			}
			type createResult struct {
				info Info
				err  error
			}
			aCh := make(chan createResult, 1)
			go func() {
				info, err := svc.create(context.Background(), "scheduled")
				aCh <- createResult{info, err}
			}()
			finished := false
			defer func() {
				_ = os.WriteFile(releasePath, []byte("go"), 0o600)
				if !finished {
					select {
					case <-aCh:
					case <-time.After(20 * time.Second):
					}
				}
			}()

			deadline := time.Now().Add(5 * time.Second)
			for {
				if _, err := os.Stat(startPath); err == nil {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("slow A upload did not start")
				}
				time.Sleep(10 * time.Millisecond)
			}
			ctx := context.Background()
			stA, err := svc.OpsStatus(ctx)
			if err != nil || stA.LastRunTrigger != "scheduled" || stA.LastRunState != OpsRunSuccess ||
				stA.LastSuccessAt == nil || stA.LastArchive == "" {
				t.Fatalf("A local outcome must be recorded before upload completes: %+v err=%v", stA, err)
			}
			aSuccessTime := *stA.LastSuccessAt
			aArchive := stA.LastArchive

			var wantArchive string
			wantLocalState := OpsRunSuccess
			wantUpload := tc.wantUpload
			if tc.bLocalFail {
				exporter.setExportError(errors.New("forced B export failure"))
				if _, err := svc.Create(ctx); err == nil {
					t.Fatal("B local failure expected")
				}
				exporter.setExportError(nil)
				wantLocalState = OpsRunFailed
				wantArchive = aArchive
			} else {
				infoB, err := svc.create(ctx, "manual")
				if err != nil {
					t.Fatalf("B create failed: %v", err)
				}
				wantArchive = infoB.Name
				beforeRelease, err := svc.OpsStatus(ctx)
				if err != nil || beforeRelease.LastUploadState != wantUpload {
					t.Fatalf("B upload outcome not visible before slow A completes: %+v err=%v, want upload %s", beforeRelease, err, wantUpload)
				}
			}

			if err := os.WriteFile(releasePath, []byte("go"), 0o600); err != nil {
				t.Fatal(err)
			}
			rA := <-aCh
			finished = true
			if rA.err != nil {
				t.Fatalf("slow A local archive failed: %v", rA.err)
			}

			restarted := &Service{Dir: dir, Maildir: mailDir, Export: &opsTestExporter{}}
			got, err := restarted.OpsStatus(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if got.LastRunTrigger != "manual" || got.LastRunState != wantLocalState ||
				got.LastArchive != wantArchive || got.LastUploadState != wantUpload {
				t.Fatalf("status regressed after slow A finished: got %+v, want trigger=manual state=%s archive=%s upload=%s", got, wantLocalState, wantArchive, wantUpload)
			}
			if tc.bLocalFail && (got.LastSuccessAt == nil || !got.LastSuccessAt.Equal(aSuccessTime)) {
				t.Fatalf("last success time regressed/changed after B failure: %+v", got.LastSuccessAt)
			}
			if !tc.bLocalFail && (got.LastSuccessAt == nil || got.LastSuccessAt.Before(aSuccessTime)) {
				t.Fatalf("last success time moved backwards: %+v", got.LastSuccessAt)
			}

			if err := os.Remove(restarted.uploadStatusPath(wantArchive)); err != nil && !errors.Is(err, os.ErrNotExist) {
				t.Fatal(err)
			}
			afterRemove, err := restarted.OpsStatus(ctx)
			if err != nil || afterRemove.LastUploadState != wantUpload {
				t.Fatalf("after sidecar removal upload=%s err=%v, want %s", afterRemove.LastUploadState, err, wantUpload)
			}
		})
	}
}

func TestPreGateCancellationDoesNotOverwriteBackupStatusAndStartedCancelDoes(t *testing.T) {
	mailDir := t.TempDir()
	writeMaildirFile(t, mailDir, "alice@example.com/INBOX/cur/msg.eml", "Subject: cancel policy\r\n\r\nbody")
	svc := &Service{Dir: t.TempDir(), Maildir: mailDir, Export: &opsTestExporter{}, AllowPlaintext: true}
	if _, err := svc.Create(context.Background()); err != nil {
		t.Fatal(err)
	}
	before, err := svc.OpsStatus(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	gateRelease, err := svc.AcquireRestore(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	waitCtx, cancelWait := context.WithCancel(context.Background())
	resCh := make(chan error, 1)
	go func() {
		_, err := svc.Create(waitCtx)
		resCh <- err
	}()
	time.Sleep(30 * time.Millisecond)
	cancelWait()
	time.Sleep(20 * time.Millisecond)
	gateRelease()
	if err := <-resCh; !errors.Is(err, context.Canceled) {
		t.Fatalf("waiting create error = %v, want context canceled", err)
	}
	preCtx, preCancel := context.WithCancel(context.Background())
	preCancel()
	if _, err := svc.Create(preCtx); !errors.Is(err, context.Canceled) {
		t.Fatalf("pre-canceled create error = %v", err)
	}
	after, err := svc.OpsStatus(context.Background())
	if err != nil || after.LastRunTrigger != before.LastRunTrigger || after.LastRunState != before.LastRunState ||
		after.LastRunAt == nil || before.LastRunAt == nil || !after.LastRunAt.Equal(*before.LastRunAt) {
		t.Fatalf("pre-gate cancellation changed status: before=%+v after=%+v err=%v", before, after, err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	canceling := &cancelingExporter{cancel: cancel}
	svcCancel := &Service{Dir: t.TempDir(), Maildir: mailDir, Export: canceling, AllowPlaintext: true}
	if _, err := svcCancel.Create(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("started canceled create err = %v", err)
	}
	st, err := svcCancel.OpsStatus(context.Background())
	if err != nil || st.LastRunState != OpsRunFailed || st.LastRunTrigger != "manual" {
		t.Fatalf("started cancellation status = %+v err=%v, want manual failed", st, err)
	}
}

func TestCorruptOrUnknownUploadStateNormalizesToUnknown(t *testing.T) {
	mailDir := t.TempDir()
	writeMaildirFile(t, mailDir, "alice@example.com/INBOX/cur/msg.eml", "Subject: corrupt upload state\r\n\r\nbody")
	svc := &Service{Dir: t.TempDir(), Maildir: mailDir, Export: &opsTestExporter{}, AllowPlaintext: true}
	info, err := svc.Create(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(svc.uploadStatusPath(info.Name)); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(svc.opsStatusPath())
	if err != nil {
		t.Fatal(err)
	}
	corrupted := strings.Replace(string(raw), `"upload_state": "disabled"`, `"upload_state": "corrupt-state"`, 1)
	if err := os.WriteFile(svc.opsStatusPath(), []byte(corrupted), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := svc.OpsStatus(context.Background())
	if err != nil || got.LastUploadState != OpsUploadUnknown {
		t.Fatalf("corrupt persisted upload state = %q err=%v, want unknown", got.LastUploadState, err)
	}
	if err := os.WriteFile(svc.uploadStatusPath(info.Name), []byte(`{"state":"weird-state"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	got2, err := svc.OpsStatus(context.Background())
	if err != nil || got2.LastUploadState != OpsUploadUnknown {
		t.Fatalf("unknown sidecar state = %q err=%v, want unknown", got2.LastUploadState, err)
	}
}
