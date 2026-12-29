package maildir

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// EnsureFolder creates the Maildir tmp/new/cur directories for a folder.
func (s *Store) EnsureFolder(ownerEmail, folder string) error {
	suffix, err := SanitizeFolder(folder)
	if err != nil {
		return err
	}
	base := filepath.Join(s.UserDir(ownerEmail), suffix)
	for _, sub := range []string{"tmp", "new", "cur"} {
		if err := os.MkdirAll(filepath.Join(base, sub), 0o700); err != nil {
			return err
		}
	}
	return nil
}

// MoveFile moves a message file on disk into dstFolder and returns its new relative path.
func (s *Store) MoveFile(ownerEmail, srcRel, dstFolder string) (string, error) {
	clean, err := cleanRelativePath(srcRel)
	if err != nil {
		return "", err
	}
	if err := s.EnsureFolder(ownerEmail, dstFolder); err != nil {
		return "", err
	}
	suffix, err := SanitizeFolder(dstFolder)
	if err != nil {
		return "", err
	}
	srcFull := filepath.Join(s.UserDir(ownerEmail), clean)
	dstDir := filepath.Join(s.UserDir(ownerEmail), suffix, "cur")
	dstFull := filepath.Join(dstDir, filepath.Base(clean))
	if srcFull == dstFull {
		return filepath.ToSlash(srcRel), nil
	}
	if _, err := os.Stat(dstFull); err == nil {
		dstFull = filepath.Join(dstDir, filepath.Base(clean)+".moved")
	}
	rel, err := filepath.Rel(s.UserDir(ownerEmail), dstFull)
	if err != nil {
		return "", err
	}
	dstRel := filepath.ToSlash(rel)
	if err := s.MovePath(ownerEmail, srcRel, dstRel); err != nil {
		return "", err
	}
	return dstRel, nil
}

// MovePath atomically renames one message path, preserving its exact Maildir filename.
func (s *Store) MovePath(ownerEmail, srcRel, dstRel string) error {
	cleanSrc, err := cleanRelativePath(srcRel)
	if err != nil {
		return err
	}
	cleanDst, err := cleanRelativePath(dstRel)
	if err != nil {
		return err
	}
	srcFull := filepath.Join(s.UserDir(ownerEmail), cleanSrc)
	dstFull := filepath.Join(s.UserDir(ownerEmail), cleanDst)
	if srcFull == dstFull {
		return nil
	}
	if _, err := os.Lstat(srcFull); err != nil {
		return err
	}
	if _, err := os.Lstat(dstFull); err == nil {
		return fmt.Errorf("destination path already exists: %s", filepath.ToSlash(dstRel))
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dstFull), 0o700); err != nil {
		return err
	}
	if err := os.Rename(srcFull, dstFull); err != nil {
		return err
	}
	if err := syncDir(filepath.Dir(dstFull)); err != nil {
		return err
	}
	return syncDir(filepath.Dir(srcFull))
}

// StageRemove atomically moves a message out of Maildir cur/new into tmp so it can
// be restored if the metadata update fails.
func (s *Store) StageRemove(ownerEmail, relpath string) (string, error) {
	clean, err := cleanRelativePath(relpath)
	if err != nil {
		return "", err
	}
	full := filepath.Join(s.UserDir(ownerEmail), clean)
	info, err := os.Lstat(full)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("message path is not a regular file")
	}
	messageDir := filepath.Dir(full)
	boxDir := messageDir
	if base := filepath.Base(messageDir); base == "cur" || base == "new" {
		boxDir = filepath.Dir(messageDir)
	}
	tmpDir := filepath.Join(boxDir, "tmp")
	if err := os.MkdirAll(tmpDir, 0o700); err != nil {
		return "", err
	}
	name := fmt.Sprintf(".mailgo-delete-%d.P%dV%d", time.Now().UnixNano(), os.Getpid(), counter.Add(1))
	staged := filepath.Join(tmpDir, name)
	if err := os.Rename(full, staged); err != nil {
		return "", err
	}
	if err := syncDir(tmpDir); err != nil {
		_ = os.Rename(staged, full)
		return "", err
	}
	if err := syncDir(messageDir); err != nil {
		_ = os.Rename(staged, full)
		return "", err
	}
	rel, err := filepath.Rel(s.UserDir(ownerEmail), staged)
	if err != nil {
		_ = os.Rename(staged, full)
		return "", err
	}
	return filepath.ToSlash(rel), nil
}

// Purge permanently removes a previously staged file.
func (s *Store) Purge(ownerEmail, relpath string) error {
	err := s.Remove(ownerEmail, relpath)
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

// RemoveFolder removes an entire folder directory after its messages have been removed.
func (s *Store) RemoveFolder(ownerEmail, folder string) error {
	if strings.EqualFold(strings.TrimSpace(folder), "INBOX") || strings.TrimSpace(folder) == "" {
		return fmt.Errorf("cannot remove INBOX")
	}
	suffix, err := SanitizeFolder(folder)
	if err != nil {
		return err
	}
	base := filepath.Join(s.UserDir(ownerEmail), suffix)
	clean := filepath.Clean(base)
	if clean == filepath.Clean(s.UserDir(ownerEmail)) || !strings.HasPrefix(clean, filepath.Clean(s.UserDir(ownerEmail))+string(os.PathSeparator)) {
		return fmt.Errorf("unsafe folder path")
	}
	return os.RemoveAll(clean)
}

// CopyTo streams an existing message file into another folder and applies seen flag.
func (s *Store) CopyTo(ownerEmail, srcRel, dstFolder string, flags []string) (string, int64, error) {
	rc, err := s.Open(ownerEmail, srcRel)
	if err != nil {
		return "", 0, err
	}
	defer rc.Close()
	rel, size, err := s.Deliver(ownerEmail, dstFolder, rc)
	if err != nil {
		return "", 0, err
	}
	newRel, ferr := s.SyncFlags(ownerEmail, rel, flags, true)
	if ferr != nil {
		wrapped := fmt.Errorf("sync copied message flags: %w", ferr)
		if removeErr := s.Remove(ownerEmail, rel); removeErr != nil {
			log.Printf("maildir orphan: copied file %s remains after flag sync failure: %v", rel, removeErr)
			return "", 0, errors.Join(wrapped, fmt.Errorf("remove copied file %q: %w", rel, removeErr))
		}
		return "", 0, wrapped
	}
	return newRel, size, nil
}

// Remove deletes a message file from disk.
func (s *Store) Remove(ownerEmail, relpath string) error {
	clean, err := cleanRelativePath(relpath)
	if err != nil {
		return err
	}
	return os.Remove(filepath.Join(s.UserDir(ownerEmail), clean))
}
