package backup

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/z1HwanG/MailGo/internal/config"
)

const maxRuntimeConfigSnapshotBytes = 4 << 20

// ExtractRuntimeConfigFile verifies the complete archive and manifest, then writes the
// whitelisted runtime configuration snapshot to a new exclusive 0600 output file. It is
// intended for offline bare-metal recovery before config.Load/DB/listeners start and never
// applies the snapshot. On any write failure the newly created output file is removed.
func ExtractRuntimeConfigFile(archivePath, outputPath, encryptionKey string) error {
	if archivePath == "" || outputPath == "" {
		return errors.New("archive path and new output path are required")
	}
	base := filepath.Base(archivePath)
	if !validArchiveName(base) {
		return fmt.Errorf("archive must be a .zip or %s file", EncryptedArchiveSuffix)
	}
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	if !st.Mode().IsRegular() {
		return errors.New("archive path is not a regular file")
	}
	opened, err := openArchiveFile(f, st.Size(), IsEncryptedArchiveName(base), encryptionKey)
	if err != nil {
		return err
	}
	defer opened.Close()
	if _, err := verifyOpened(opened); err != nil {
		return err
	}
	var snapshotData []byte
	found := false
	for _, zf := range opened.zr.File {
		if zf.Name != RuntimeConfigEntry {
			continue
		}
		found = true
		rc, err := zf.Open()
		if err != nil {
			return err
		}
		data, readErr := io.ReadAll(io.LimitReader(rc, maxRuntimeConfigSnapshotBytes+1))
		_ = rc.Close()
		if readErr != nil {
			return readErr
		}
		if len(data) > maxRuntimeConfigSnapshotBytes {
			return errors.New("runtime configuration snapshot is too large")
		}
		if !json.Valid(data) {
			return errors.New("runtime configuration snapshot is not valid JSON")
		}
		var snapshot config.RuntimeConfigSnapshot
		if err := json.Unmarshal(data, &snapshot); err != nil {
			return fmt.Errorf("invalid runtime configuration snapshot: %w", err)
		}
		if snapshot.Format != config.RuntimeSnapshotFormat {
			return fmt.Errorf("unsupported runtime configuration snapshot format %q", snapshot.Format)
		}
		snapshotData = data
		break
	}
	if !found {
		return errors.New("runtime configuration snapshot missing in archive")
	}

	out, err := os.OpenFile(outputPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return fmt.Errorf("output file already exists: %s", outputPath)
		}
		return err
	}
	removeOutput := func() {
		_ = os.Remove(outputPath)
	}
	if err := out.Chmod(0o600); err != nil {
		_ = out.Close()
		removeOutput()
		return err
	}
	if _, err := out.Write(snapshotData); err != nil {
		_ = out.Close()
		removeOutput()
		return err
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		removeOutput()
		return err
	}
	if err := out.Close(); err != nil {
		removeOutput()
		return err
	}
	return nil
}
