// Package maildir implements streaming Maildir delivery and reindexing support.
package maildir

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"time"
)

var counter atomic.Uint64

// Store manages Maildir folders rooted at a single directory on the host.
type Store struct {
	Root string
}

// SanitizeFolder restricts folder names to simple mailboxes or dot-separated paths.
func SanitizeFolder(folder string) (string, error) {
	if folder == "" || folder == "INBOX" {
		return "", nil
	}
	clean := strings.TrimPrefix(folder, ".")
	if clean == "" || strings.Contains(clean, "..") || strings.ContainsAny(clean, `/\`) {
		return "", fmt.Errorf("invalid folder name %q", folder)
	}
	return "." + clean, nil
}

// UserDir returns the root Maildir directory for an account.
func (s *Store) UserDir(email string) string {
	return filepath.Join(s.Root, filepath.FromSlash(email))
}

// syncDir fsyncs a directory so a preceding rename survives a crash. Windows
// does not support directory fsync and returns early.
func syncDir(dir string) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	if err := d.Sync(); err != nil {
		_ = d.Close()
		return err
	}
	return d.Close()
}

func cleanRelativePath(relpath string) (string, error) {
	clean := filepath.Clean(filepath.FromSlash(relpath))
	if clean == "." || filepath.IsAbs(clean) || strings.HasPrefix(clean, "..") {
		return "", fmt.Errorf("invalid relative path")
	}
	return clean, nil
}

// Deliver streams a message from r into tmp/, fsyncs it, and atomically renames it to new/.
// Callers record metadata in PostgreSQL only after this method succeeds.
func (s *Store) Deliver(email, folder string, r io.Reader) (relpath string, size int64, err error) {
	suffix, err := SanitizeFolder(folder)
	if err != nil {
		return "", 0, err
	}
	base := filepath.Join(s.UserDir(email), suffix)
	tmpDir := filepath.Join(base, "tmp")
	newDir := filepath.Join(base, "new")
	if err := os.MkdirAll(tmpDir, 0o700); err != nil {
		return "", 0, err
	}
	if err := os.MkdirAll(newDir, 0o700); err != nil {
		return "", 0, err
	}

	name := fmt.Sprintf("%d.M%dP%dV%d.%s", time.Now().Unix(), os.Getpid(), counter.Add(1), time.Now().Nanosecond(), s.safeHost())
	tmpPath := filepath.Join(tmpDir, name)
	finalPath := filepath.Join(newDir, name)

	f, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", 0, err
	}
	size, err = io.Copy(f, r)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(tmpPath)
		return "", 0, err
	}
	if err := os.Rename(tmpPath, finalPath); err != nil {
		_ = os.Remove(tmpPath)
		return "", 0, err
	}
	if err := syncDir(newDir); err != nil {
		_ = os.Remove(finalPath)
		return "", 0, err
	}
	if err := syncDir(tmpDir); err != nil {
		_ = os.Remove(finalPath)
		return "", 0, err
	}
	rel, err := filepath.Rel(s.UserDir(email), finalPath)
	if err != nil {
		return "", size, err
	}
	return filepath.ToSlash(rel), size, nil
}

func (s *Store) safeHost() string {
	if s.Root == "" {
		return "mail"
	}
	return "mail"
}

// Open opens a message file for streaming to IMAP or POP clients.
func (s *Store) Open(email, relpath string) (io.ReadCloser, error) {
	clean, err := cleanRelativePath(relpath)
	if err != nil {
		return nil, err
	}
	return os.Open(filepath.Join(s.UserDir(email), clean))
}

// EnsureFlagsSync mirrors \Seen (\S) etc. onto the Maildir filename suffix (:2,S).
func (s *Store) SetSeen(email, relpath string, seen bool) (string, error) {
	flags := []string{}
	if seen {
		flags = append(flags, `\Seen`)
	}
	return s.SyncFlags(email, relpath, flags, true)
}

// SyncFlags updates the Maildir info suffix to reflect \Seen and \Flagged while preserving relpath folder.
func (s *Store) SyncFlags(email, relpath string, flags []string, syncSeen bool) (string, error) {
	clean, err := cleanRelativePath(relpath)
	if err != nil {
		return "", err
	}
	full := filepath.Join(s.UserDir(email), clean)
	info, err := os.Lstat(full)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("message path is not a regular file")
	}
	dir := filepath.Dir(full)
	name := filepath.Base(full)
	sep := ":"
	if runtime.GOOS == "windows" {
		sep = ";"
	}
	parts := strings.SplitN(name, sep+"2,", 2)
	stem := parts[0]
	existing := ""
	if len(parts) == 2 {
		existing = parts[1]
	}
	wantSeen := false
	for _, f := range flags {
		switch strings.ToLower(f) {
		case `\seen`:
			wantSeen = true
		case `\flagged`:
			if !strings.Contains(existing, "F") {
				existing += "F"
			}
		}
	}
	if !hasFlagStr(flags, `\Flagged`) {
		existing = strings.ReplaceAll(existing, "F", "")
	}
	if syncSeen {
		existing = strings.ReplaceAll(existing, "S", "")
		if wantSeen {
			existing += "S"
		}
	}
	var suffix string
	if existing != "" {
		chars := []rune(existing)
		sortRunes(chars)
		suffix = sep + "2," + string(chars)
	}
	newName := stem + suffix
	if newName == name {
		return filepath.ToSlash(clean), nil
	}
	dst := filepath.Join(dir, newName)
	if _, err := os.Lstat(dst); err == nil {
		return "", fmt.Errorf("destination path already exists: %s", filepath.ToSlash(filepath.Join(filepath.Dir(clean), newName)))
	} else if !os.IsNotExist(err) {
		return "", err
	}
	if err := os.Rename(full, dst); err != nil {
		return "", err
	}
	if err := syncDir(dir); err != nil {
		_ = os.Rename(dst, full)
		return "", err
	}
	newRel, err := filepath.Rel(s.UserDir(email), dst)
	return filepath.ToSlash(newRel), err
}

func hasFlagStr(flags []string, target string) bool {
	for _, f := range flags {
		if strings.EqualFold(f, target) {
			return true
		}
	}
	return false
}

func sortRunes(r []rune) {
	for i := 1; i < len(r); i++ {
		for j := i; j > 0 && r[j] < r[j-1]; j-- {
			r[j], r[j-1] = r[j-1], r[j]
		}
	}
}

// FlagsFromRelPath extracts standard Maildir info flags (S, F, R, T, D) from a filename.
func FlagsFromRelPath(relpath string) []string {
	name := filepath.Base(relpath)
	idx := strings.LastIndex(name, ":2,")
	if idx < 0 {
		idx = strings.LastIndex(name, ";2,")
	}
	if idx < 0 {
		return []string{}
	}
	info := name[idx+3:]
	out := []string{}
	if strings.Contains(info, "S") {
		out = append(out, `\Seen`)
	}
	if strings.Contains(info, "F") {
		out = append(out, `\Flagged`)
	}
	if strings.Contains(info, "R") {
		out = append(out, `\Answered`)
	}
	if strings.Contains(info, "T") {
		out = append(out, `\Deleted`)
	}
	if strings.Contains(info, "D") {
		out = append(out, `\Draft`)
	}
	return out
}
