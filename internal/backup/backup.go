// Package backup creates and verifies streaming backup archives from the admin UI.
package backup

import (
	"archive/zip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/z1HwanG/MailGo/internal/config"
	"github.com/z1HwanG/MailGo/internal/maildir"
)

// Exporter supplies core account/domain rows without requiring pg_dump in the container.
type Exporter interface {
	ExportCoreTables(ctx context.Context) (map[string][]map[string]any, error)
}

// MessageFlagRow records persisted message flags without bloating core.json.
type MessageFlagRow struct {
	OwnerEmail string   `json:"owner_email"`
	RelPath    string   `json:"relpath"`
	Flags      []string `json:"flags"`
}

// MessageFlagsExporter is optionally implemented by Exporter to stream flags separately.
type MessageFlagsExporter interface {
	WriteMessageFlagsJSONL(ctx context.Context, w io.Writer) error
}

// MessageIndexChecker is implemented by Exporter to check whether a Maildir file has a
// committed message index row. Backup uses it only for dedicated DSN filenames.
type MessageIndexChecker interface {
	HasMessageIndex(ctx context.Context, owner, relpath string) (bool, error)
}

const (
	messageFlagsEntry  = "database/message-flags.jsonl"
	RuntimeConfigEntry = "config/runtime.json"
)

// Manifest describes archive contents and integrity hashes.
type Manifest struct {
	CreatedAt time.Time         `json:"created_at"`
	Version   string            `json:"version"`
	Files     map[string]string `json:"sha256"`
}

// Info summarizes a stored backup file for the admin list.
type Info struct {
	Name      string       `json:"name"`
	SizeBytes int64        `json:"size_bytes"`
	CreatedAt time.Time    `json:"created_at"`
	Encrypted bool         `json:"encrypted"`
	Upload    UploadStatus `json:"upload"`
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

	EncryptionKey string
	// AllowPlaintext permits creating plaintext archives while no encryption key is set.
	AllowPlaintext bool
	UploadCommand  string
	UploadTimeout  time.Duration
	uploadEnv      []string

	wakeMu      sync.Mutex
	wake        chan struct{}
	gateOnce    sync.Once
	gate        chan struct{}
	opsStatusMu sync.Mutex
}

// Schedule controls automatic backup timing and retention.
type Schedule struct {
	Interval time.Duration
	Keep     int
}

// Encryption modes reported for new backup creation.
const (
	EncryptionModeEncrypted = "encrypted" // a configured key encrypts new backups
	EncryptionModePlaintext = "plaintext" // plaintext archives explicitly allowed
	EncryptionModeBlocked   = "blocked"   // new backups refused until a key is configured
)

// EncryptionMode reports how new backups are created. A configured key always wins,
// so an enabled plaintext choice never weakens encryption.
func EncryptionMode(key string, allowPlaintext bool) string {
	switch {
	case key != "":
		return EncryptionModeEncrypted
	case allowPlaintext:
		return EncryptionModePlaintext
	default:
		return EncryptionModeBlocked
	}
}

// EncryptionMode reports how this service creates new backups.
func (s *Service) EncryptionMode() string {
	return EncryptionMode(s.EncryptionKey, s.AllowPlaintext)
}

// Persisted schedule setting keys.
const (
	SettingInterval = "backup_interval"
	SettingKeep     = "backup_keep"
)

// ScheduleProvider returns the current persisted backup schedule.
type ScheduleProvider func(context.Context) (Schedule, error)

// ScheduleFromSettings overlays persisted values on defaults. Missing or invalid values
// retain the supplied fallback, preserving environment-based behavior for old installs.
func ScheduleFromSettings(values map[string]string, fallback Schedule) Schedule {
	schedule := fallback
	if raw, ok := values[SettingInterval]; ok {
		if interval, err := time.ParseDuration(strings.TrimSpace(raw)); err == nil && interval >= 0 {
			schedule.Interval = interval
		}
	}
	if raw, ok := values[SettingKeep]; ok {
		if keep, err := strconv.Atoi(strings.TrimSpace(raw)); err == nil && keep >= 0 {
			schedule.Keep = keep
		}
	}
	return schedule
}

// AcquireRestore holds the shared backup/restore gate until the returned release
// function is called, preventing backups from observing a half-restored state.
func (s *Service) AcquireRestore(ctx context.Context) (func(), error) {
	return s.acquireGate(ctx)
}

// acquireGate serializes backups and restores while honoring caller cancellation.
func (s *Service) acquireGate(ctx context.Context) (func(), error) {
	s.gateOnce.Do(func() { s.gate = make(chan struct{}, 1) })
	select {
	case s.gate <- struct{}{}:
		return func() { <-s.gate }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// Create streams Maildir plus exported database rows into a single zip file on disk.
// Concurrent manual and scheduled calls are serialized, Maildir tmp entries are skipped,
// and files that vanish during the walk (concurrent delivery or flag rename) are ignored.
func (s *Service) Create(ctx context.Context) (Info, error) {
	return s.create(ctx, "manual")
}

func (s *Service) create(ctx context.Context, trigger string) (info Info, err error) {
	if err := ctx.Err(); err != nil {
		return Info{}, err
	}
	release, err := s.acquireGate(ctx)
	if err != nil {
		return Info{}, err
	}
	if err := ctx.Err(); err != nil {
		// Canceled while waiting for the gate: work never started, so keep prior status.
		release()
		return Info{}, err
	}
	gateReleased := false
	defer func() {
		if !gateReleased {
			release()
		}
	}()
	localRecorded := false
	// LIFO order runs this local-failure record before releasing the gate, preserving
	// local run order even when a failure is canceled or returned early.
	defer func() {
		if !localRecorded {
			s.recordOpsLocalRun(trigger, info, err)
		}
	}()
	if err := ctx.Err(); err != nil {
		return Info{}, err
	}
	// Refuse an unencrypted archive before any temporary file, export, upload, or
	// pruning happens. The failure is recorded like any other failed backup run.
	if s.EncryptionKey == "" && !s.AllowPlaintext {
		return Info{}, fmt.Errorf("%w: set BACKUP_ENCRYPTION_KEY to at least 16 bytes and keep an offline copy of the key, or set BACKUP_ALLOW_PLAINTEXT=true to explicitly allow plaintext archives", ErrBackupEncryptionKeyMissing)
	}
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return Info{}, err
	}
	tmpPattern := "backup-*.partial"
	encrypted := s.EncryptionKey != ""
	if encrypted {
		tmpPattern = "backup-*.enc.partial"
	}
	tmp, err := os.CreateTemp(s.Dir, tmpPattern)
	if err != nil {
		return Info{}, err
	}
	tmpName := tmp.Name()
	closed := false
	defer func() {
		if !closed {
			_ = tmp.Close()
		}
		_ = os.Remove(tmpName)
	}()

	var out io.Writer = tmp
	var enc io.WriteCloser
	if encrypted {
		enc, err = newEncryptedArchiveWriter(tmp, s.EncryptionKey)
		if err != nil {
			return Info{}, err
		}
		out = enc
	}

	hashes := make(map[string]string)
	zw := zip.NewWriter(out)
	indexChecker, hasIndexChecker := s.Export.(MessageIndexChecker)
	err = walkMaildirFiles(ctx, s.Maildir, func(relSlash, path string) error {
		include, includeErr := shouldArchiveMaildirFile(ctx, relSlash, indexChecker, hasIndexChecker)
		if includeErr != nil {
			return includeErr
		}
		if !include {
			return nil
		}
		archiveName := "maildir/" + relSlash
		h, ok, err := addMaildirFile(ctx, zw, archiveName, path)
		if err != nil {
			return err
		}
		if ok {
			hashes[archiveName] = h
		}
		return nil
	})
	if err != nil {
		return Info{}, err
	}
	if err := ctx.Err(); err != nil {
		return Info{}, err
	}

	rows, err := s.Export.ExportCoreTables(ctx)
	if err != nil {
		return Info{}, err
	}
	if err := ctx.Err(); err != nil {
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
	if flagsExporter, ok := s.Export.(MessageFlagsExporter); ok {
		fw, err := zw.Create(messageFlagsEntry)
		if err != nil {
			return Info{}, err
		}
		hw := sha256.New()
		if err := flagsExporter.WriteMessageFlagsJSONL(ctx, io.MultiWriter(fw, hw)); err != nil {
			return Info{}, err
		}
		hashes[messageFlagsEntry] = hex.EncodeToString(hw.Sum(nil))
	}
	snapshot, err := config.RuntimeSnapshotJSON(encrypted)
	if err != nil {
		return Info{}, err
	}
	hs := sha256.Sum256(snapshot)
	hashes[RuntimeConfigEntry] = hex.EncodeToString(hs[:])
	sw, err := zw.Create(RuntimeConfigEntry)
	if err != nil {
		return Info{}, err
	}
	if _, err := sw.Write(snapshot); err != nil {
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
	if enc != nil {
		if err := enc.Close(); err != nil {
			return Info{}, err
		}
	}
	if err := tmp.Sync(); err != nil {
		return Info{}, err
	}
	if err := tmp.Close(); err != nil {
		return Info{}, err
	}
	closed = true

	name, err := s.allocateBackupName(m.CreatedAt, encrypted)
	if err != nil {
		return Info{}, err
	}
	finalName := filepath.Join(s.Dir, name)
	if err := os.Rename(tmpName, finalName); err != nil {
		return Info{}, err
	}
	if err := syncDir(s.Dir); err != nil {
		return Info{}, err
	}
	st, err := os.Stat(finalName)
	if err != nil {
		return Info{}, err
	}
	finalInfo := Info{Name: name, SizeBytes: st.Size(), CreatedAt: m.CreatedAt, Encrypted: encrypted}
	// Persist local outcome inside gate execution order before releasing the gate; upload
	// stays outside the gate and updates only its own matching archive summary later.
	localSeq := s.recordOpsLocalRun(trigger, finalInfo, nil)
	localRecorded = true
	gateReleased = true
	release()
	uploadStatus := s.performUpload(name)
	s.recordOpsUploadResult(localSeq, name, uploadStatus)
	finalInfo.Upload = uploadStatus
	return finalInfo, nil
}

func (s *Service) allocateBackupName(createdAt time.Time, encrypted bool) (string, error) {
	base := "backup-" + createdAt.UTC().Format("20060102-150405")
	ext := ".zip"
	if encrypted {
		ext = EncryptedArchiveSuffix
	}
	for attempt := 0; attempt < 16; attempt++ {
		var token [4]byte
		if _, err := rand.Read(token[:]); err != nil {
			return "", err
		}
		name := base + "-" + hex.EncodeToString(token[:]) + ext
		_, statErr := os.Stat(filepath.Join(s.Dir, name))
		if errors.Is(statErr, os.ErrNotExist) {
			return name, nil
		}
		if statErr != nil {
			return "", statErr
		}
	}
	return "", errors.New("failed to allocate a unique backup name")
}

const restoreStagingPrefix = ".restore-staging-"

func walkMaildirFiles(ctx context.Context, root string, fn func(relSlash, path string) error) error {
	return filepath.Walk(root, func(path string, info os.FileInfo, walkErr error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if walkErr != nil {
			if path != root && errors.Is(walkErr, fs.ErrNotExist) {
				return nil
			}
			return walkErr
		}
		if info == nil {
			return nil
		}
		if info.IsDir() {
			if path != root && skipMaildirDir(info.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if !info.Mode().IsRegular() || skipMaildirEntry(info.Name()) {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		return fn(filepath.ToSlash(rel), path)
	})
}

// shouldArchiveMaildirFile keeps ordinary Maildir behavior unchanged and filters only exact
// dedicated bounce DSN filenames (including moved/flags suffixes) that do not have a committed
// message index row for their actual owner and full relative path. Queue/bounce status tables
// are intentionally not consulted, so delivered DSNs survive queue deletion or old restores
// while unfinished/cancelled/orphaned files stay out of archives.
func shouldArchiveMaildirFile(ctx context.Context, relSlash string, checker MessageIndexChecker, hasChecker bool) (bool, error) {
	base := path.Base(relSlash)
	if _, ok := maildir.ParseBounceFileName(base); !ok {
		return true, nil
	}
	idx := strings.IndexByte(relSlash, '/')
	if idx <= 0 || idx == len(relSlash)-1 {
		return false, nil
	}
	owner := relSlash[:idx]
	ownerRel := relSlash[idx+1:]
	if !hasChecker {
		return false, fmt.Errorf("backup cannot check message index for DSN file %s", relSlash)
	}
	indexed, err := checker.HasMessageIndex(ctx, owner, ownerRel)
	if err != nil {
		return false, fmt.Errorf("check message index for DSN file %s: %w", relSlash, err)
	}
	return indexed, nil
}

func skipMaildirDir(name string) bool {
	return name == "tmp" || strings.HasPrefix(name, restoreStagingPrefix)
}

func skipMaildirEntry(name string) bool {
	return strings.HasPrefix(name, ".restore-")
}

// addMaildirFile opens path before creating the zip entry so a file that vanishes between
// the directory walk and the open is skipped without leaving an unlisted entry in the archive.
// The boolean reports whether the entry was written.
func addMaildirFile(ctx context.Context, zw *zip.Writer, name, path string) (string, bool, error) {
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "", false, nil
		}
		return "", false, err
	}
	defer f.Close()
	w, err := zw.Create(name)
	if err != nil {
		return "", false, err
	}
	hw := sha256.New()
	if _, err := copyWithContext(ctx, io.MultiWriter(w, hw), f); err != nil {
		return "", false, err
	}
	return hex.EncodeToString(hw.Sum(nil)), true, nil
}

func copyWithContext(ctx context.Context, dst io.Writer, src io.Reader) (int64, error) {
	buf := make([]byte, 32*1024)
	var written int64
	for {
		if err := ctx.Err(); err != nil {
			return written, err
		}
		n, readErr := src.Read(buf)
		if n > 0 {
			copied, writeErr := dst.Write(buf[:n])
			written += int64(copied)
			if writeErr != nil {
				return written, writeErr
			}
			if copied != n {
				return written, io.ErrShortWrite
			}
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				return written, nil
			}
			return written, readErr
		}
	}
}

func syncDir(dir string) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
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
		if e.IsDir() || !validArchiveName(e.Name()) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, Info{
			Name:      e.Name(),
			SizeBytes: info.Size(),
			CreatedAt: info.ModTime().UTC(),
			Encrypted: IsEncryptedArchiveName(e.Name()),
			Upload:    s.readUploadStatus(e.Name()),
		})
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
	release, err := s.acquireGate(context.Background())
	if err != nil {
		return nil, err
	}
	defer release()
	return s.pruneLocked(keep)
}

// pruneLocked runs without the gate; callers must hold the shared gate.
func (s *Service) pruneLocked(keep int) ([]string, error) {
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
		if e.IsDir() || !strings.HasPrefix(e.Name(), "backup-") || !validArchiveName(e.Name()) {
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
		s.removeUploadStatus(b.name)
		removed = append(removed, b.name)
	}
	return removed, firstErr
}

// RunScheduler creates backups according to the latest schedule and prunes old archives.
// Settings changes wake the loop immediately, so interval and retention changes apply
// without restarting the process. It runs an initial backup when no recent backup exists.
func (s *Service) RunScheduler(ctx context.Context, provider ScheduleProvider) {
	for {
		schedule, err := provider(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			log.Printf("backup schedule settings failed: %v", err)
			if !s.wait(ctx, time.Minute) {
				return
			}
			continue
		}
		if schedule.Interval <= 0 {
			if !s.wait(ctx, 0) {
				return
			}
			continue
		}
		delay := s.nextDelay(time.Now(), schedule.Interval)
		if delay > 0 {
			if !s.wait(ctx, delay) {
				return
			}
			continue
		}
		createCtx, cancel := context.WithTimeout(ctx, 30*time.Minute)
		info, err := s.create(createCtx, "scheduled")
		cancel()
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			log.Printf("automatic backup failed: %v", err)
			if !s.wait(ctx, schedule.Interval) {
				return
			}
			continue
		}
		log.Printf("automatic backup created: %s (%d bytes)", info.Name, info.SizeBytes)
		keep := schedule.Keep
		if latest, providerErr := provider(ctx); providerErr == nil {
			keep = latest.Keep
		}
		removed, pruneErr := s.Prune(keep)
		if pruneErr != nil {
			log.Printf("backup retention cleanup failed: %v", pruneErr)
		}
		if len(removed) > 0 {
			log.Printf("backup retention removed %d old archive(s)", len(removed))
		}
	}
}

// NotifyScheduleChanged wakes the scheduler to reload settings and recalculate the next run.
func (s *Service) NotifyScheduleChanged() {
	wake := s.wakeChannel()
	select {
	case wake <- struct{}{}:
	default:
	}
}

func (s *Service) wakeChannel() chan struct{} {
	s.wakeMu.Lock()
	defer s.wakeMu.Unlock()
	if s.wake == nil {
		s.wake = make(chan struct{}, 1)
	}
	return s.wake
}

func (s *Service) wait(ctx context.Context, delay time.Duration) bool {
	wake := s.wakeChannel()
	if delay <= 0 {
		select {
		case <-ctx.Done():
			return false
		case <-wake:
			return true
		}
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	case <-wake:
		return true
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

// Open returns the stored archive file (ciphertext when encrypted) for download.
func (s *Service) Open(name string) (*os.File, error) {
	if !validArchiveName(name) {
		return nil, errInvalidBackupName
	}
	return os.Open(filepath.Join(s.Dir, name))
}

// Remove deletes a completed backup archive and its upload status sidecar by name.
func (s *Service) Remove(name string) error {
	if !validArchiveName(name) {
		return errInvalidBackupName
	}
	release, err := s.acquireGate(context.Background())
	if err != nil {
		return err
	}
	defer release()
	if err := os.Remove(filepath.Join(s.Dir, name)); err != nil {
		return err
	}
	s.removeUploadStatus(name)
	return syncDir(s.Dir)
}

// ReadCoreRows extracts database/core.json from a verified archive for restore.
func (s *Service) ReadCoreRows(name string) (map[string][]map[string]any, error) {
	opened, err := s.openZip(name)
	if err != nil {
		return nil, err
	}
	defer opened.Close()
	var rows map[string][]map[string]any
	for _, zf := range opened.zr.File {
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

// ReadMessageFlags reads optional message flag rows. Old backups without the entry return nil.
func (s *Service) ReadMessageFlags(name string) ([]MessageFlagRow, error) {
	opened, err := s.openZip(name)
	if err != nil {
		return nil, err
	}
	defer opened.Close()
	for _, zf := range opened.zr.File {
		if zf.Name != messageFlagsEntry {
			continue
		}
		rc, err := zf.Open()
		if err != nil {
			return nil, err
		}
		defer rc.Close()
		var out []MessageFlagRow
		dec := json.NewDecoder(rc)
		for {
			var row MessageFlagRow
			if err := dec.Decode(&row); err != nil {
				if errors.Is(err, io.EOF) {
					return out, nil
				}
				return nil, err
			}
			out = append(out, row)
		}
	}
	return nil, nil
}

// ReadRuntimeConfig extracts the whitelisted runtime configuration snapshot from an archive.
func (s *Service) ReadRuntimeConfig(name string) (config.RuntimeConfigSnapshot, error) {
	opened, err := s.openZip(name)
	if err != nil {
		return config.RuntimeConfigSnapshot{}, err
	}
	defer opened.Close()
	for _, zf := range opened.zr.File {
		if zf.Name != RuntimeConfigEntry {
			continue
		}
		rc, err := zf.Open()
		if err != nil {
			return config.RuntimeConfigSnapshot{}, err
		}
		var snapshot config.RuntimeConfigSnapshot
		err = json.NewDecoder(rc).Decode(&snapshot)
		_ = rc.Close()
		if err != nil {
			return config.RuntimeConfigSnapshot{}, err
		}
		return snapshot, nil
	}
	return config.RuntimeConfigSnapshot{}, fmt.Errorf("runtime configuration snapshot missing")
}

type stagedRestoreFile struct {
	relSlash string
	size     int64
}

// RestoreStage is a validated Maildir extraction waiting to be committed into the live
// Maildir tree. Nothing under dest is modified until Commit is called.
type RestoreStage struct {
	dest  string
	dir   string
	files []stagedRestoreFile
	Stats RestoreStats
}

// StageRestore extracts every Maildir entry into a private staging directory inside dest.
// Invalid paths, corrupt entries, duplicates, and cancellations abort before any live file
// is touched, so a failed restore can be retried without leaving a half-restored mailbox.
func (s *Service) StageRestore(ctx context.Context, name, dest string) (*RestoreStage, error) {
	opened, err := s.openZip(name)
	if err != nil {
		return nil, err
	}
	defer opened.Close()
	if err := os.MkdirAll(dest, 0o700); err != nil {
		return nil, err
	}
	stageDir, err := os.MkdirTemp(dest, restoreStagingPrefix+"*")
	if err != nil {
		return nil, err
	}
	stage := &RestoreStage{dest: dest, dir: stageDir}
	committed := false
	defer func() {
		if !committed {
			_ = os.RemoveAll(stageDir)
		}
	}()

	seen := make(map[string]bool)
	for _, zf := range opened.zr.File {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !strings.HasPrefix(zf.Name, "maildir/") || zf.FileInfo().IsDir() {
			continue
		}
		rel := strings.TrimPrefix(zf.Name, "maildir/")
		cleanRel, pathErr := cleanRestorePath(rel)
		if pathErr != nil {
			return nil, fmt.Errorf("%s: %w", rel, pathErr)
		}
		relSlash := filepath.ToSlash(cleanRel)
		if isTransientMaildirPath(relSlash) {
			continue
		}
		if seen[relSlash] {
			return nil, fmt.Errorf("duplicate restore entry %s", rel)
		}
		seen[relSlash] = true
		rc, err := zf.Open()
		if err != nil {
			return nil, fmt.Errorf("%s: %w", rel, err)
		}
		written, writeErr := writeRestoreFile(ctx, filepath.Join(stageDir, cleanRel), rc)
		_ = rc.Close()
		if writeErr != nil {
			return nil, fmt.Errorf("%s: %w", rel, writeErr)
		}
		stage.files = append(stage.files, stagedRestoreFile{relSlash: relSlash, size: written})
		stage.Stats.FilesRestored++
		stage.Stats.BytesRestored += written
		stage.Stats.RestoredPaths = append(stage.Stats.RestoredPaths, relSlash)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	committed = true
	return stage, nil
}

// Commit moves staged files into dest with atomic renames. Failed files are reported and
// left out of RestoredPaths, so retrying the same restore completes the remaining work.
func (stage *RestoreStage) Commit(ctx context.Context) (RestoreStats, error) {
	var stats RestoreStats
	var restoreErrs []error
	const maxReportedErrors = 5
	touchedDirs := make(map[string]bool)
	for _, file := range stage.files {
		if err := ctx.Err(); err != nil {
			stats.FilesFailed++
			if len(restoreErrs) < maxReportedErrors {
				restoreErrs = append(restoreErrs, err)
			}
			continue
		}
		rel := filepath.FromSlash(file.relSlash)
		src := filepath.Join(stage.dir, rel)
		dst := filepath.Join(stage.dest, rel)
		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			stats.FilesFailed++
			if len(restoreErrs) < maxReportedErrors {
				restoreErrs = append(restoreErrs, fmt.Errorf("%s: %w", file.relSlash, err))
			}
			continue
		}
		if err := os.Rename(src, dst); err != nil {
			stats.FilesFailed++
			if len(restoreErrs) < maxReportedErrors {
				restoreErrs = append(restoreErrs, fmt.Errorf("%s: %w", file.relSlash, err))
			}
			continue
		}
		touchedDirs[filepath.Dir(dst)] = true
		stats.FilesRestored++
		stats.BytesRestored += file.size
		stats.RestoredPaths = append(stats.RestoredPaths, file.relSlash)
	}
	if stats.FilesFailed > len(restoreErrs) {
		restoreErrs = append(restoreErrs, fmt.Errorf("%d additional files failed", stats.FilesFailed-len(restoreErrs)))
	}
	for dir := range touchedDirs {
		if err := syncDir(dir); err != nil {
			restoreErrs = append(restoreErrs, fmt.Errorf("sync %s: %w", dir, err))
		}
	}
	return stats, errors.Join(restoreErrs...)
}

// Close removes the staging directory and any files that were not committed.
func (stage *RestoreStage) Close() error {
	if stage == nil || stage.dir == "" {
		return nil
	}
	return os.RemoveAll(stage.dir)
}

// RestoreMaildir validates, stages, and commits a Maildir restore into dest.
func (s *Service) RestoreMaildir(name, dest string) (RestoreStats, error) {
	ctx := context.Background()
	release, err := s.AcquireRestore(ctx)
	if err != nil {
		return RestoreStats{}, err
	}
	defer release()
	stage, err := s.StageRestore(ctx, name, dest)
	if err != nil {
		return RestoreStats{}, err
	}
	defer stage.Close()
	return stage.Commit(ctx)
}

func isTransientMaildirPath(relSlash string) bool {
	for _, part := range strings.Split(relSlash, "/") {
		if part == "tmp" || strings.HasPrefix(part, ".restore-") {
			return true
		}
	}
	return false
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

func writeRestoreFile(ctx context.Context, dest string, src io.Reader) (int64, error) {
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
	written, err := copyWithContext(ctx, tmp, src)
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
	opened, err := s.openZip(name)
	if err != nil {
		return Manifest{}, err
	}
	defer opened.Close()
	return verifyOpened(opened)
}

func verifyOpened(opened *openedArchive) (Manifest, error) {
	var m Manifest
	if opened.encrypted != nil {
		if err := opened.encrypted.verifyAll(); err != nil {
			return m, err
		}
	}
	manifestFound := false
	archiveFiles := make(map[string]*zip.File, len(opened.zr.File))
	for _, zf := range opened.zr.File {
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
