package maildir

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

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
	for _, f := range flags {
		if f == `\Seen` {
			if newRel, ferr := s.SetSeen(ownerEmail, rel, true); ferr == nil {
				rel = newRel
			}
		}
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
