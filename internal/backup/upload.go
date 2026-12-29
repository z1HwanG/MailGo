package backup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Upload states persisted in archive sidecar status files and returned by backup APIs.
const (
	UploadStateDisabled    = "disabled"
	UploadStateSuccess     = "success"
	UploadStateFailed      = "failed"
	UploadStateNotRecorded = "not_recorded"
)

const (
	uploadStatusSuffix   = ".upload.json"
	defaultUploadTimeout = 5 * time.Minute
)

// UploadStatus describes the offsite upload outcome for one backup archive.
type UploadStatus struct {
	State      string     `json:"state"`
	Error      string     `json:"error,omitempty"`
	ExitCode   *int       `json:"exit_code,omitempty"`
	StartedAt  *time.Time `json:"started_at,omitempty"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
}

var uploadAllowedEnvKeys = map[string]bool{
	"path":        true,
	"home":        true,
	"userprofile": true,
	"tmpdir":      true,
	"temp":        true,
	"tmp":         true,
	"lang":        true,
	"lc_all":      true,
	"tz":          true,
	"systemroot":  true,
	"windir":      true,
}

func sanitizedUploadEnv(extra []string) []string {
	var env []string
	for _, kv := range os.Environ() {
		key := kv
		if i := strings.IndexByte(kv, '='); i >= 0 {
			key = kv[:i]
		}
		if uploadAllowedEnvKeys[strings.ToLower(key)] {
			env = append(env, kv)
		}
	}
	env = append(env, extra...)
	return env
}

func (s *Service) uploadStatusPath(name string) string {
	return filepath.Join(s.Dir, name+uploadStatusSuffix)
}

func (s *Service) readUploadStatus(name string) UploadStatus {
	data, err := os.ReadFile(s.uploadStatusPath(name))
	if err != nil {
		state := UploadStateNotRecorded
		if s.UploadCommand == "" {
			state = UploadStateDisabled
		}
		return UploadStatus{State: state}
	}
	var status UploadStatus
	if err := json.Unmarshal(data, &status); err != nil || status.State == "" {
		return UploadStatus{State: UploadStateNotRecorded}
	}
	return status
}

func (s *Service) writeUploadStatus(name string, status UploadStatus) error {
	data, err := json.MarshalIndent(status, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.Dir, ".upload-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, s.uploadStatusPath(name)); err != nil {
		return err
	}
	return syncDir(s.Dir)
}

func (s *Service) removeUploadStatus(name string) {
	if err := os.Remove(s.uploadStatusPath(name)); err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Printf("backup upload status remove failed archive=%s: %v", name, err)
	}
}

func (s *Service) uploadTimeout() time.Duration {
	if s.UploadTimeout > 0 {
		return s.UploadTimeout
	}
	return defaultUploadTimeout
}

// performUpload runs the configured offsite executable hook with its own bounded timeout,
// persists sanitized status, and never returns an error that would discard the already-finalized
// local archive. It runs outside the backup/restore gate and is independent of caller cancellation
// so HTTP disconnects cannot kill an in-progress upload; manual and scheduled backups behave alike.
func (s *Service) performUpload(name string) UploadStatus {
	status := UploadStatus{State: UploadStateDisabled}
	if s.UploadCommand != "" {
		status.State = UploadStateFailed
		started := time.Now().UTC()
		status.StartedAt = &started
		absArchive, absErr := filepath.Abs(filepath.Join(s.Dir, name))
		runCtx, cancel := context.WithTimeout(context.Background(), s.uploadTimeout())
		switch {
		case absErr != nil || !filepath.IsAbs(s.UploadCommand):
			status.Error = "upload hook is not configured with an absolute executable path"
		case !filepath.IsAbs(absArchive):
			status.Error = "backup archive path is not absolute"
		default:
			cmd := exec.CommandContext(runCtx, s.UploadCommand, absArchive)
			cmd.Env = sanitizedUploadEnv(s.uploadEnv)
			cmd.Dir = filepath.Dir(absArchive)
			err := cmd.Run()
			switch {
			case err == nil:
				status.State = UploadStateSuccess
			case errors.Is(runCtx.Err(), context.DeadlineExceeded):
				status.Error = "upload hook timed out"
			case errors.Is(runCtx.Err(), context.Canceled):
				status.Error = "upload hook canceled"
			default:
				var exitErr *exec.ExitError
				if errors.As(err, &exitErr) {
					code := exitErr.ExitCode()
					status.ExitCode = &code
					status.Error = fmt.Sprintf("upload hook failed (exit status %d)", code)
				} else {
					status.Error = "upload hook failed to start"
				}
			}
		}
		cancel()
		finished := time.Now().UTC()
		status.FinishedAt = &finished
	}
	if _, err := os.Stat(filepath.Join(s.Dir, name)); errors.Is(err, os.ErrNotExist) {
		log.Printf("backup upload archive=%s state=%s status_skipped=archive_removed", name, status.State)
		return status
	}
	if err := s.writeUploadStatus(name, status); err != nil {
		log.Printf("backup upload status write failed archive=%s: %v", name, err)
	}
	if status.State == UploadStateFailed {
		exitCode := any(nil)
		if status.ExitCode != nil {
			exitCode = *status.ExitCode
		}
		log.Printf("backup upload archive=%s state=failed error=%q exit_code=%v", name, status.Error, exitCode)
	} else {
		log.Printf("backup upload archive=%s state=%s", name, status.State)
	}
	return status
}
