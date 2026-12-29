package backup

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"time"
)

// Ops backup run outcome values.
const (
	OpsRunSuccess = "success"
	OpsRunFailed  = "failed"
	OpsRunUnknown = "unknown"

	OpsUploadSuccess  = "success"
	OpsUploadFailed   = "failed"
	OpsUploadTimeout  = "timeout"
	OpsUploadDisabled = "disabled"
	OpsUploadUnknown  = "unknown"

	opsBackupStatusFilename = ".mailgo-backup-status.json"
)

// BackupOpsStatus keeps local backup execution outcome and offsite upload completion
// separate. LastLocalSeq orders local runs (serialized by the backup gate); upload
// summary fields belong to LastArchive and LastUploadLocalSeq so a slow upload from an
// older archive cannot overwrite a newer archive's local or upload result. It contains
// no error strings, credentials, or absolute paths.
type BackupOpsStatus struct {
	LastRunTrigger     string     `json:"trigger,omitempty"`
	LastRunState       string     `json:"state,omitempty"`
	LastRunAt          *time.Time `json:"last_run_at,omitempty"`
	LastSuccessAt      *time.Time `json:"last_success_at,omitempty"`
	LastLocalSeq       uint64     `json:"last_local_seq,omitempty"`
	LastArchive        string     `json:"last_archive,omitempty"`
	LastUploadLocalSeq uint64     `json:"last_upload_local_seq,omitempty"`
	LastUploadState    string     `json:"upload_state,omitempty"`
	LastUploadAt       *time.Time `json:"upload_at,omitempty"`
}

func (s *Service) opsStatusPath() string {
	return filepath.Join(s.Dir, opsBackupStatusFilename)
}

func classifyOpsUpload(status UploadStatus) string {
	switch status.State {
	case UploadStateSuccess:
		return OpsUploadSuccess
	case UploadStateDisabled:
		return OpsUploadDisabled
	case UploadStateFailed:
		if status.Error == "upload hook timed out" {
			return OpsUploadTimeout
		}
		return OpsUploadFailed
	default:
		return OpsUploadUnknown
	}
}

func normalizeOpsUploadState(state string) string {
	switch state {
	case OpsUploadSuccess, OpsUploadFailed, OpsUploadTimeout, OpsUploadDisabled:
		return state
	default:
		return OpsUploadUnknown
	}
}

// readOpsStatusFile reads the small sidecar while the caller holds opsStatusMu.
func (s *Service) readOpsStatusFile() (BackupOpsStatus, error) {
	data, err := os.ReadFile(s.opsStatusPath())
	if errors.Is(err, os.ErrNotExist) {
		return BackupOpsStatus{}, nil
	}
	if err != nil {
		return BackupOpsStatus{}, err
	}
	var state BackupOpsStatus
	if err := json.Unmarshal(data, &state); err != nil {
		return BackupOpsStatus{}, err
	}
	return state, nil
}

// recordOpsLocalRun persists local backup completion/failure before the backup gate is
// released and before any offsite upload starts. Local runs are therefore ordered by
// actual gate execution and never move LastSuccessAt backwards. A failed local run leaves
// the latest archive/upload summary untouched so its in-flight upload can still converge.
func (s *Service) recordOpsLocalRun(trigger string, info Info, runErr error) uint64 {
	s.opsStatusMu.Lock()
	defer s.opsStatusMu.Unlock()
	state, err := s.readOpsStatusFile()
	if err != nil {
		log.Printf("ops backup local status read failed")
		state = BackupOpsStatus{}
	}
	state.LastLocalSeq++
	seq := state.LastLocalSeq
	now := time.Now().UTC()
	state.LastRunTrigger = trigger
	state.LastRunAt = &now
	if runErr != nil {
		state.LastRunState = OpsRunFailed
		state.LastUploadState = normalizeOpsUploadState(state.LastUploadState)
	} else {
		state.LastRunState = OpsRunSuccess
		state.LastSuccessAt = &now
		state.LastArchive = info.Name
		state.LastUploadLocalSeq = seq
		state.LastUploadState = OpsUploadUnknown // upload is running outside the gate
		state.LastUploadAt = nil
	}
	if err := s.writeOpsStatus(state); err != nil {
		log.Printf("ops backup local status write failed")
	}
	return seq
}

// recordOpsUploadResult records upload completion outside the backup gate without
// touching local run fields. It only updates the summary when the completed archive is
// still the tracked latest upload archive, preventing late A uploads from erasing B.
func (s *Service) recordOpsUploadResult(localSeq uint64, archive string, upload UploadStatus) {
	if localSeq == 0 || archive == "" {
		return
	}
	s.opsStatusMu.Lock()
	defer s.opsStatusMu.Unlock()
	state, err := s.readOpsStatusFile()
	if err != nil {
		return
	}
	if state.LastArchive != archive || state.LastUploadLocalSeq != localSeq {
		return
	}
	state.LastUploadState = classifyOpsUpload(upload)
	if upload.FinishedAt != nil {
		at := *upload.FinishedAt
		state.LastUploadAt = &at
	} else {
		now := time.Now().UTC()
		state.LastUploadAt = &now
	}
	if err := s.writeOpsStatus(state); err != nil {
		log.Printf("ops backup upload summary write failed")
	}
}

func (s *Service) writeOpsStatus(state BackupOpsStatus) error {
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.Dir, ".ops-status-*.tmp")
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
	if err := os.Rename(tmpName, s.opsStatusPath()); err != nil {
		return err
	}
	return syncDir(s.Dir)
}

// OpsStatus returns the persisted summary, consulting the existing upload sidecar for
// the tracked archive when still present without listing archives or touching the gate.
// Unknown/corrupt upload state values always normalize to unknown.
func (s *Service) OpsStatus(ctx context.Context) (BackupOpsStatus, error) {
	if err := ctx.Err(); err != nil {
		return BackupOpsStatus{}, err
	}
	s.opsStatusMu.Lock()
	defer s.opsStatusMu.Unlock()
	data, err := os.ReadFile(s.opsStatusPath())
	if errors.Is(err, os.ErrNotExist) {
		return BackupOpsStatus{}, nil
	}
	if err != nil {
		return BackupOpsStatus{}, err
	}
	var state BackupOpsStatus
	if err := json.Unmarshal(data, &state); err != nil {
		return BackupOpsStatus{}, err
	}
	if state.LastRunState != OpsRunSuccess && state.LastRunState != OpsRunFailed {
		state.LastRunState = OpsRunUnknown
	}
	state.LastUploadState = normalizeOpsUploadState(state.LastUploadState)
	if state.LastArchive != "" {
		_, statErr := os.Stat(s.uploadStatusPath(state.LastArchive))
		side := s.readUploadStatus(state.LastArchive)
		if statErr == nil && side.State != UploadStateNotRecorded {
			state.LastUploadState = normalizeOpsUploadState(classifyOpsUpload(side))
			if side.FinishedAt != nil {
				at := *side.FinishedAt
				state.LastUploadAt = &at
			}
		}
	}
	return state, nil
}
