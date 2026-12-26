package maildir

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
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
	clean := filepath.Clean(filepath.FromSlash(srcRel))
	if filepath.IsAbs(clean) || strings.HasPrefix(clean, "..") {
		return "", fmt.Errorf("invalid relative path")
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
	if err := os.Rename(srcFull, dstFull); err != nil {
		return "", err
	}
	rel, err := filepath.Rel(s.UserDir(ownerEmail), dstFull)
	if err != nil {
		return "", err
	}
	return filepath.ToSlash(rel), nil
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
	if newRel, ferr := s.SyncFlags(ownerEmail, rel, flags, true); ferr == nil {
		rel = newRel
	}
	return rel, size, nil
}

// Remove deletes a message file from disk.
func (s *Store) Remove(ownerEmail, relpath string) error {
	clean := filepath.Clean(filepath.FromSlash(relpath))
	if filepath.IsAbs(clean) || strings.HasPrefix(clean, "..") {
		return fmt.Errorf("invalid relative path")
	}
	return os.Remove(filepath.Join(s.UserDir(ownerEmail), clean))
}
