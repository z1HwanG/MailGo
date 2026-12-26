// Package backup creates and verifies streaming backup archives from the admin UI.
package backup

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Exporter supplies core account/domain rows without requiring pg_dump in the container.
type Exporter interface {
	ExportCoreTables(ctx context.Context) (map[string][]map[string]any, error)
}

// Manifest describes archive contents and integrity hashes.
type Manifest struct {
	CreatedAt time.Time         `json:"created_at"`
	Version   string            `json:"version"`
	Files     map[string]string `json:"sha256"`
}

// Info summarizes a stored backup file for the admin list.
type Info struct {
	Name      string    `json:"name"`
	SizeBytes int64     `json:"size_bytes"`
	CreatedAt time.Time `json:"created_at"`
}

// RestoreStats summarizes a streaming Maildir restore.
type RestoreStats struct {
	FilesRestored int      `json:"files_restored"`
	FilesFailed   int      `json:"files_failed"`
	BytesRestored int64    `json:"bytes_restored"`
	RestoredPaths []string `json:"-"`
}

// Service manages backup creation, listing, and verification.
type Service struct {
	Dir     string
	Maildir string
	Export  Exporter
}

// Create streams Maildir plus exported database rows into a single zip file on disk.
func (s *Service) Create(ctx context.Context) (Info, error) {
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return Info{}, err
	}
	tmp, err := os.CreateTemp(s.Dir, "backup-*.partial")
	if err != nil {
		return Info{}, err
	}
	tmpName := tmp.Name()
	defer func() {
		tmp.Close()
		_ = os.Remove(tmpName)
	}()

	hashes := make(map[string]string)
	zw := zip.NewWriter(tmp)
	err = filepath.Walk(s.Maildir, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if info.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(s.Maildir, path)
		if err != nil {
			return err
		}
		archiveName := "maildir/" + filepath.ToSlash(rel)
		h, err := writeFileEntry(zw, archiveName, path)
		if err != nil {
			return err
		}
		hashes[archiveName] = h
		return nil
	})
	if err != nil {
		return Info{}, err
	}

	rows, err := s.Export.ExportCoreTables(ctx)
	if err != nil {
		return Info{}, err
	}
	data, err := json.Marshal(rows)
	if err != nil {
		return Info{}, err
	}
	h := sha256.Sum256(data)
	hashes["database/core.json"] = hex.EncodeToString(h[:])
	w, err := zw.Create("database/core.json")
	if err != nil {
		return Info{}, err
	}
	if _, err := w.Write(data); err != nil {
		return Info{}, err
	}

	m := Manifest{CreatedAt: time.Now().UTC(), Version: "1", Files: hashes}
	mData, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return Info{}, err
	}
	mw, err := zw.Create("manifest.json")
	if err != nil {
		return Info{}, err
	}
	if _, err := mw.Write(mData); err != nil {
		return Info{}, err
	}
	if err := zw.Close(); err != nil {
		return Info{}, err
	}
	base := "backup-" + time.Now().UTC().Format("20060102-150405")
	name := base + ".zip"
	finalName := filepath.Join(s.Dir, name)
	for i := 1; ; i++ {
		_, statErr := os.Stat(finalName)
		if statErr == nil {
			name = fmt.Sprintf("%s-%d.zip", base, i)
			finalName = filepath.Join(s.Dir, name)
			continue
		}
		if os.IsNotExist(statErr) {
			break
		}
		return Info{}, statErr
	}
	if err := tmp.Close(); err != nil {
		return Info{}, err
	}
	if err := os.Rename(tmpName, finalName); err != nil {
		return Info{}, err
	}
	st, _ := os.Stat(finalName)
	return Info{Name: name, SizeBytes: st.Size(), CreatedAt: m.CreatedAt}, nil
}

func writeFileEntry(zw *zip.Writer, name, path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	w, err := zw.Create(name)
	if err != nil {
		return "", err
	}
	hw := sha256.New()
	if _, err := io.Copy(io.MultiWriter(w, hw), f); err != nil {
		return "", err
	}
	return hex.EncodeToString(hw.Sum(nil)), nil
}

// List returns all completed backup archives newest first.
func (s *Service) List() ([]Info, error) {
	entries, err := os.ReadDir(s.Dir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Info
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".zip") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, Info{Name: e.Name(), SizeBytes: info.Size(), CreatedAt: info.ModTime().UTC()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

// Prune removes the oldest completed backups so at most keep archives remain.
// A keep value of zero disables cleanup and keeps every backup.
func (s *Service) Prune(keep int) ([]string, error) {
	if keep <= 0 {
		return nil, nil
	}
	entries, err := os.ReadDir(s.Dir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	type candidate struct {
		name    string
		modTime time.Time
	}
	var backups []candidate
	for _, e := range entries {
		if e.IsDir() || !strings.HasPrefix(e.Name(), "backup-") || !strings.HasSuffix(e.Name(), ".zip") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		backups = append(backups, candidate{name: e.Name(), modTime: info.ModTime()})
	}
	if len(backups) <= keep {
		return nil, nil
	}
	sort.Slice(backups, func(i, j int) bool { return backups[i].modTime.After(backups[j].modTime) })
	var removed []string
	var firstErr error
	for _, b := range backups[keep:] {
		if err := os.Remove(filepath.Join(s.Dir, b.name)); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		removed = append(removed, b.name)
	}
	return removed, firstErr
}

// RunScheduler creates backups on the configured interval and prunes old archives.
// It runs an initial backup immediately when no recent backup exists.
func (s *Service) RunScheduler(ctx context.Context, interval time.Duration, keep int) {
	if interval <= 0 {
		return
	}
	for {
		delay := s.nextDelay(time.Now(), interval)
		if delay > 0 {
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
				continue
			}
		}
		createCtx, cancel := context.WithTimeout(ctx, 30*time.Minute)
		info, err := s.Create(createCtx)
		cancel()
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			log.Printf("automatic backup failed: %v", err)
			timer := time.NewTimer(interval)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
			continue
		}
		log.Printf("automatic backup created: %s (%d bytes)", info.Name, info.SizeBytes)
		removed, pruneErr := s.Prune(keep)
		if pruneErr != nil {
			log.Printf("backup retention cleanup failed: %v", pruneErr)
		}
		if len(removed) > 0 {
			log.Printf("backup retention removed %d old archive(s)", len(removed))
		}
	}
}

func (s *Service) nextDelay(now time.Time, interval time.Duration) time.Duration {
	items, err := s.List()
	if err != nil || len(items) == 0 {
		return 0
	}
	elapsed := now.Sub(items[0].CreatedAt)
	if elapsed >= interval {
		return 0
	}
	return interval - elapsed
}

// Open verifies the filename is inside the backup directory and returns the archive for download.
func (s *Service) Open(name string) (*os.File, error) {
	if strings.Contains(name, "/") || strings.Contains(name, `\`) || strings.Contains(name, "..") {
		return nil, fmt.Errorf("invalid backup name")
	}
	return os.Open(filepath.Join(s.Dir, name))
}

// Remove deletes a completed backup archive by name.
func (s *Service) Remove(name string) error {
	if strings.Contains(name, "/") || strings.Contains(name, `\`) || strings.Contains(name, "..") || !strings.HasSuffix(name, ".zip") {
		return fmt.Errorf("invalid backup name")
	}
	return os.Remove(filepath.Join(s.Dir, name))
}

// ReadCoreRows extracts database/core.json from a verified archive for restore.
func (s *Service) ReadCoreRows(name string) (map[string][]map[string]any, error) {
	f, err := s.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	zr, err := zip.NewReader(f, st.Size())
	if err != nil {
		return nil, err
	}
	var rows map[string][]map[string]any
	for _, zf := range zr.File {
		if zf.Name != "database/core.json" {
			continue
		}
		rc, err := zf.Open()
		if err != nil {
			return nil, err
		}
		err = json.NewDecoder(rc).Decode(&rows)
		_ = rc.Close()
		if err != nil {
			return nil, err
		}
	}
	if rows == nil {
		rows = map[string][]map[string]any{}
	}
	return rows, nil
}

// RestoreMaildir streams Maildir entries from a verified archive into dest.
// Each file is written to a temporary file and atomically renamed into place.
func (s *Service) RestoreMaildir(name, dest string) (RestoreStats, error) {
	var stats RestoreStats
	f, err := s.Open(name)
	if err != nil {
		return stats, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return stats, err
	}
	zr, err := zip.NewReader(f, st.Size())
	if err != nil {
		return stats, err
	}
	if err := os.MkdirAll(dest, 0o700); err != nil {
		return stats, err
	}

	var restoreErrs []error
	const maxReportedErrors = 5
	for _, zf := range zr.File {
		if !strings.HasPrefix(zf.Name, "maildir/") || zf.FileInfo().IsDir() {
			continue
		}
		rel := strings.TrimPrefix(zf.Name, "maildir/")
		cleanRel, pathErr := cleanRestorePath(rel)
		if pathErr != nil {
			stats.FilesFailed++
			if len(restoreErrs) < maxReportedErrors {
				restoreErrs = append(restoreErrs, fmt.Errorf("%s: %w", rel, pathErr))
			}
			continue
		}
		rc, err := zf.Open()
		if err != nil {
			stats.FilesFailed++
			if len(restoreErrs) < maxReportedErrors {
				restoreErrs = append(restoreErrs, fmt.Errorf("%s: %w", rel, err))
			}
			continue
		}
		written, writeErr := writeRestoreFile(filepath.Join(dest, cleanRel), rc)
		_ = rc.Close()
		if writeErr != nil {
			stats.FilesFailed++
			if len(restoreErrs) < maxReportedErrors {
				restoreErrs = append(restoreErrs, fmt.Errorf("%s: %w", rel, writeErr))
			}
			continue
		}
		stats.FilesRestored++
		stats.BytesRestored += written
		stats.RestoredPaths = append(stats.RestoredPaths, filepath.ToSlash(cleanRel))
	}
	if stats.FilesFailed > len(restoreErrs) {
		restoreErrs = append(restoreErrs, fmt.Errorf("%d additional files failed", stats.FilesFailed-len(restoreErrs)))
	}
	return stats, errors.Join(restoreErrs...)
}

func cleanRestorePath(rel string) (string, error) {
	if rel == "" || strings.Contains(rel, `\`) || path.IsAbs(rel) || path.Clean(rel) != rel {
		return "", fmt.Errorf("invalid restore path")
	}
	if rel == "." || rel == ".." || strings.HasPrefix(rel, "../") {
		return "", fmt.Errorf("invalid restore path")
	}
	return filepath.FromSlash(rel), nil
}

func writeRestoreFile(dest string, src io.Reader) (int64, error) {
	dir := filepath.Dir(dest)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return 0, err
	}
	tmp, err := os.CreateTemp(dir, ".restore-*")
	if err != nil {
		return 0, err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return 0, err
	}
	written, err := io.Copy(tmp, src)
	if err == nil {
		err = tmp.Sync()
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return written, err
	}
	if err := os.Rename(tmpName, dest); err != nil {
		return written, err
	}
	return written, nil
}

// Verify checks manifest and archive entries in both directions, then validates SHA256 hashes.
func (s *Service) Verify(name string) (Manifest, error) {
	f, err := s.Open(name)
	if err != nil {
		return Manifest{}, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return Manifest{}, err
	}
	zr, err := zip.NewReader(f, st.Size())
	if err != nil {
		return Manifest{}, err
	}
	var m Manifest
	manifestFound := false
	archiveFiles := make(map[string]*zip.File, len(zr.File))
	for _, zf := range zr.File {
		if _, exists := archiveFiles[zf.Name]; exists {
			return m, fmt.Errorf("duplicate archive entry %s", zf.Name)
		}
		archiveFiles[zf.Name] = zf
		if zf.Name != "manifest.json" {
			continue
		}
		manifestFound = true
		rc, err := zf.Open()
		if err != nil {
			return m, err
		}
		err = json.NewDecoder(rc).Decode(&m)
		_ = rc.Close()
		if err != nil {
			return m, err
		}
	}
	if !manifestFound || m.Files == nil {
		return m, fmt.Errorf("manifest missing")
	}
	if _, ok := m.Files["database/core.json"]; !ok {
		return m, fmt.Errorf("manifest missing database/core.json")
	}
	for name, want := range m.Files {
		if name == "manifest.json" {
			return m, fmt.Errorf("manifest cannot list itself")
		}
		if _, ok := archiveFiles[name]; !ok {
			return m, fmt.Errorf("archive missing %s", name)
		}
		if want == "" {
			return m, fmt.Errorf("checksum missing for %s", name)
		}
	}
	for name := range archiveFiles {
		if name == "manifest.json" {
			continue
		}
		if _, ok := m.Files[name]; !ok {
			return m, fmt.Errorf("unexpected archive entry %s", name)
		}
	}
	for name, want := range m.Files {
		zf := archiveFiles[name]
		rc, err := zf.Open()
		if err != nil {
			return m, err
		}
		hw := sha256.New()
		_, err = io.Copy(hw, rc)
		_ = rc.Close()
		if err != nil {
			return m, err
		}
		if hex.EncodeToString(hw.Sum(nil)) != want {
			return m, fmt.Errorf("checksum mismatch for %s", name)
		}
	}
	return m, nil
}
