package maildir

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ErrAtomicPublishUnsupported reports that the filesystem cannot atomically publish a
// complete file without overwriting an existing name (hard links are unavailable). Callers
// should keep the operation pending and retry later; no partial file is placed in new/.
var ErrAtomicPublishUnsupported = errors.New("maildir: atomic no-overwrite publish unavailable")

// linkFile is replaceable in tests to exercise filesystems without hard-link support.
var linkFile = os.Link

// BounceFileName returns the dedicated, collision-resistant Maildir filename for one
// persisted bounce identity. Queue IDs are intentionally not part of the name so restoring
// Maildir into a fresh database that reuses queue IDs cannot collide with old DSN files.
func BounceFileName(bounceID string) string {
	return "mailgo-dsn-" + bounceID + ".mailgo"
}

// ParseBounceFileName recognizes the exact dedicated DSN basename, optionally followed by
// a standard Maildir info suffix (:2,flags or ;2,flags). It returns the canonical stem.
func ParseBounceFileName(base string) (string, bool) {
	stem := base
	for _, sep := range []string{":2,", ";2,"} {
		if idx := strings.LastIndex(stem, sep); idx > 0 {
			suffix := stem[idx+len(sep):]
			for i := 0; i < len(suffix); i++ {
				c := suffix[i]
				if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')) {
					return "", false
				}
			}
			stem = stem[:idx]
			break
		}
	}
	if !strings.HasPrefix(stem, "mailgo-dsn-") || !strings.HasSuffix(stem, ".mailgo") {
		return "", false
	}
	id := strings.TrimSuffix(strings.TrimPrefix(stem, "mailgo-dsn-"), ".mailgo")
	if len(id) != 32 {
		return "", false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return "", false
		}
	}
	return stem, true
}

// RelPathMatchesBounceFile reports whether relSlash has the exact canonical bounce basename
// (in any folder) with no flags suffix or only a standard Maildir flags suffix.
func RelPathMatchesBounceFile(relSlash, fileName string) bool {
	relSlash = strings.ReplaceAll(relSlash, `\`, "/")
	base := relSlash
	if idx := strings.LastIndex(relSlash, "/"); idx >= 0 {
		base = relSlash[idx+1:]
	}
	stem, ok := ParseBounceFileName(base)
	return ok && stem == fileName
}

// DeliverNamed writes a message to a deterministic Maildir filename without overwriting an
// existing regular file. The file is first written and fsynced under tmp/, then published
// atomically with an exclusive hard link. If the final file already exists, its existing
// size is returned with existed=true and no content is written. Filesystems without hard
// links return ErrAtomicPublishUnsupported instead of copying directly into new/, so a
// partial or concurrently overwritten file can never become visible. Normal Deliver
// behavior is unchanged.
func (s *Store) DeliverNamed(email, folder, name string, r io.Reader) (relpath string, size int64, existed bool, err error) {
	if name == "" || name == "." || name == ".." || strings.Contains(name, "..") || strings.ContainsAny(name, `/\`) {
		return "", 0, false, fmt.Errorf("invalid delivery filename")
	}
	suffix, err := SanitizeFolder(folder)
	if err != nil {
		return "", 0, false, err
	}
	base := filepath.Join(s.UserDir(email), suffix)
	tmpDir := filepath.Join(base, "tmp")
	newDir := filepath.Join(base, "new")
	if err := os.MkdirAll(tmpDir, 0o700); err != nil {
		return "", 0, false, err
	}
	if err := os.MkdirAll(newDir, 0o700); err != nil {
		return "", 0, false, err
	}
	finalPath := filepath.Join(newDir, name)
	rel, relErr := filepath.Rel(s.UserDir(email), finalPath)
	if relErr != nil {
		return "", 0, false, relErr
	}
	relSlash := filepath.ToSlash(rel)

	existingSize := func() (int64, error) {
		info, statErr := os.Lstat(finalPath)
		if statErr != nil {
			return 0, statErr
		}
		if !info.Mode().IsRegular() {
			return 0, fmt.Errorf("delivery destination is not a regular file: %s", relSlash)
		}
		return info.Size(), nil
	}
	if _, statErr := os.Lstat(finalPath); statErr == nil {
		sz, err := existingSize()
		if err != nil {
			return "", 0, false, err
		}
		return relSlash, sz, true, nil
	} else if !os.IsNotExist(statErr) {
		return "", 0, false, statErr
	}

	tmpName := fmt.Sprintf(".%s.%d.P%dV%d.tmp", name, time.Now().UnixNano(), os.Getpid(), counter.Add(1))
	tmpPath := filepath.Join(tmpDir, tmpName)
	f, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", 0, false, err
	}
	size, err = io.Copy(f, r)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(tmpPath)
		return "", 0, false, err
	}
	cleanupTmp := func() { _ = os.Remove(tmpPath) }

	linkErr := linkFile(tmpPath, finalPath)
	if linkErr == nil {
		cleanupTmp()
		if err := syncDir(newDir); err != nil {
			_ = os.Remove(finalPath)
			return "", 0, false, err
		}
		if err := syncDir(tmpDir); err != nil {
			_ = os.Remove(finalPath)
			return "", 0, false, err
		}
		return relSlash, size, false, nil
	}
	if errors.Is(linkErr, os.ErrExist) {
		cleanupTmp()
		sz, statErr := existingSize()
		if statErr != nil {
			return "", 0, false, statErr
		}
		return relSlash, sz, true, nil
	}
	cleanupTmp()
	return "", 0, false, fmt.Errorf("%w: %v", ErrAtomicPublishUnsupported, linkErr)
}
