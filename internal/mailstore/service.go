// Package mailstore coordinates message metadata updates with Maildir file changes.
package mailstore

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"strings"
	"time"

	"github.com/z1HwanG/MailGo/internal/store"
)

// ErrDeleteCleanup indicates that the index row was removed but the staged
// Maildir file could not be purged. Callers must not roll back a move when this
// error is returned.
var ErrDeleteCleanup = errors.New("message deleted from index but maildir cleanup failed")

// MetadataStore is the message-index subset needed by cross-store mutations.
type MetadataStore interface {
	ListFolderMessages(ctx context.Context, owner, folder string) ([]store.MessageMeta, error)
	GetMessageByUID(ctx context.Context, owner string, id int64) (store.MessageMeta, error)
	EnsureMailbox(ctx context.Context, owner, folder string) (uint32, error)
	InsertMessageAt(ctx context.Context, owner, folder, relpath string, flags []string, size int64) (uint32, error)
	UpdateMessageRelAndFlagsIfPath(ctx context.Context, owner string, id int64, newRel string, flags []string, expectedRel string) error
	MoveMessageRelIfPath(ctx context.Context, owner string, id int64, folder, newRel, expectedFolder, expectedRel string) error
	DeleteMessageRow(ctx context.Context, owner string, id int64, relpath string) error
}

// FileStore is the Maildir subset needed for reversible message mutations.
type FileStore interface {
	Deliver(ownerEmail, folder string, r io.Reader) (string, int64, error)
	SyncFlags(owner, relpath string, flags []string, syncSeen bool) (string, error)
	MoveFile(owner, srcRel, dstFolder string) (string, error)
	MovePath(owner, srcRel, dstRel string) error
	CopyTo(ownerEmail, srcRel, dstFolder string, flags []string) (string, int64, error)
	StageRemove(owner, relpath string) (string, error)
	Purge(owner, relpath string) error
}

// Service serializes file-first updates and compensates files when metadata writes fail.
type Service struct {
	meta  MetadataStore
	files FileStore
}

func New(meta MetadataStore, files FileStore) *Service {
	return &Service{meta: meta, files: files}
}

func (s *Service) ListFolderMessages(ctx context.Context, owner, folder string) ([]store.MessageMeta, error) {
	return s.meta.ListFolderMessages(ctx, owner, folder)
}

func (s *Service) GetMessage(ctx context.Context, owner string, id int64) (store.MessageMeta, error) {
	return s.meta.GetMessageByUID(ctx, owner, id)
}

func (s *Service) EnsureMailbox(ctx context.Context, owner, folder string) (uint32, error) {
	return s.meta.EnsureMailbox(ctx, owner, folder)
}

// Append streams a message into Maildir and inserts its metadata row with a
// new UID. If metadata insertion fails, the delivered file is removed when
// possible, or logged as an orphan when cleanup cannot be confirmed.
func (s *Service) Append(ctx context.Context, owner, folder string, r io.Reader, flags []string) (uint32, store.MessageMeta, error) {
	uidV, err := s.meta.EnsureMailbox(ctx, owner, folder)
	if err != nil {
		return 0, store.MessageMeta{}, err
	}
	rel, size, err := s.files.Deliver(owner, folder, r)
	if err != nil {
		return 0, store.MessageMeta{}, err
	}
	uid, err := s.meta.InsertMessageAt(ctx, owner, folder, rel, flags, size)
	if err != nil {
		verifyCtx, cancel := compensationContext(ctx)
		defer cancel()
		rows, listErr := s.meta.ListFolderMessages(verifyCtx, owner, folder)
		if listErr != nil {
			wrapped := fmt.Errorf("verify delivered message metadata at %q: %w", rel, listErr)
			log.Printf("maildir orphan: delivered file %s in %s remains after database error %v; verification failed: %v",
				rel, folder, err, listErr)
			return 0, store.MessageMeta{}, errors.Join(err, wrapped)
		}
		for _, row := range rows {
			if row.RelPath == rel {
				appended := row
				appended.OwnerEmail = owner
				appended.Folder = folder
				if appended.SizeBytes == 0 {
					appended.SizeBytes = size
				}
				if appended.Flags == nil {
					appended.Flags = append([]string{}, flags...)
				}
				return uidV, appended, nil
			}
		}
		if purgeErr := s.files.Purge(owner, rel); purgeErr != nil {
			wrapped := fmt.Errorf("remove delivered maildir path %q after insert failure: %w", rel, purgeErr)
			log.Printf("maildir orphan: delivered file %s in %s remains after database error %v: %v",
				rel, folder, err, purgeErr)
			return 0, store.MessageMeta{}, errors.Join(err, wrapped)
		}
		return 0, store.MessageMeta{}, err
	}
	return uidV, store.MessageMeta{
		ID:         int64(uid),
		OwnerEmail: owner,
		Folder:     folder,
		RelPath:    rel,
		Flags:      append([]string{}, flags...),
		SizeBytes:  size,
	}, nil
}

func compensationContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
}

func (s *Service) SetFlags(ctx context.Context, owner string, m store.MessageMeta, flags []string) error {
	if flags == nil {
		flags = []string{}
	}
	newRel, err := s.files.SyncFlags(owner, m.RelPath, flags, true)
	if err != nil {
		return err
	}
	if err := s.meta.UpdateMessageRelAndFlagsIfPath(ctx, owner, m.ID, newRel, flags, m.RelPath); err != nil {
		verifyCtx, cancel := compensationContext(ctx)
		defer cancel()
		current, getErr := s.meta.GetMessageByUID(verifyCtx, owner, m.ID)
		if getErr == nil && current.RelPath == newRel {
			if sameFlags(current.Flags, flags) {
				return nil
			}
			return err
		}
		restoreRel := m.RelPath
		if getErr == nil && current.RelPath != "" {
			restoreRel = current.RelPath
		}
		if getErr != nil && !errors.Is(getErr, store.ErrMessageNotFound) {
			log.Printf("mailstore: message %d flag update verification failed after database error %v: %v", m.ID, err, getErr)
		}
		if newRel != restoreRel {
			if restoreErr := s.files.MovePath(owner, newRel, restoreRel); restoreErr != nil {
				wrapped := fmt.Errorf("restore maildir path %q after flag update: %w", restoreRel, restoreErr)
				log.Printf("mailstore: message %d flag compensation failed after database error %v: %v", m.ID, err, wrapped)
				return errors.Join(err, wrapped)
			}
		}
		if errors.Is(getErr, store.ErrMessageNotFound) {
			log.Printf("maildir orphan: message %d row disappeared during flag update; restored file at %s", m.ID, restoreRel)
		}
		return err
	}
	return nil
}

func (s *Service) Move(ctx context.Context, owner string, m store.MessageMeta, dest string) (store.MessageMeta, error) {
	if m.Folder == dest {
		return m, nil
	}
	if _, err := s.meta.EnsureMailbox(ctx, owner, dest); err != nil {
		return m, err
	}
	newRel, err := s.files.MoveFile(owner, m.RelPath, dest)
	if err != nil {
		return m, err
	}
	updated := m
	updated.Folder = dest
	updated.RelPath = newRel
	if err := s.meta.MoveMessageRelIfPath(ctx, owner, m.ID, dest, newRel, m.Folder, m.RelPath); err != nil {
		verifyCtx, cancel := compensationContext(ctx)
		defer cancel()
		current, getErr := s.meta.GetMessageByUID(verifyCtx, owner, m.ID)
		if getErr == nil && current.Folder == dest && current.RelPath == newRel {
			return current, nil
		}
		if getErr == nil && current.RelPath != "" {
			restoreRel := current.RelPath
			if restoreRel != newRel {
				if restoreErr := s.files.MovePath(owner, newRel, restoreRel); restoreErr != nil {
					wrapped := fmt.Errorf("restore maildir path %q after move: %w", restoreRel, restoreErr)
					log.Printf("mailstore: message %d move compensation failed after database error %v: %v", m.ID, err, wrapped)
					return m, errors.Join(err, wrapped)
				}
			}
			return m, err
		}
		if getErr != nil && !errors.Is(getErr, store.ErrMessageNotFound) {
			log.Printf("mailstore: message %d move verification failed after database error %v: %v", m.ID, err, getErr)
		}
		if restoreErr := s.files.MovePath(owner, newRel, m.RelPath); restoreErr != nil {
			wrapped := fmt.Errorf("restore maildir path %q after move: %w", m.RelPath, restoreErr)
			log.Printf("mailstore: message %d move compensation failed after database error %v: %v", m.ID, err, wrapped)
			return m, errors.Join(err, wrapped)
		}
		if errors.Is(getErr, store.ErrMessageNotFound) {
			log.Printf("maildir orphan: message %d row disappeared during move; restored file at %s", m.ID, m.RelPath)
		}
		return m, err
	}
	return updated, nil
}

// Copy duplicates a message into another folder and inserts a new metadata row
// with a new UID. If metadata insertion fails, the copied file is removed when
// possible, or logged as an orphan when cleanup cannot be confirmed.
func (s *Service) Copy(ctx context.Context, owner string, m store.MessageMeta, dest string) (store.MessageMeta, error) {
	if _, err := s.meta.EnsureMailbox(ctx, owner, dest); err != nil {
		return m, err
	}
	newRel, size, err := s.files.CopyTo(owner, m.RelPath, dest, m.Flags)
	if err != nil {
		return m, err
	}
	uid, err := s.meta.InsertMessageAt(ctx, owner, dest, newRel, m.Flags, size)
	if err != nil {
		verifyCtx, cancel := compensationContext(ctx)
		defer cancel()
		rows, listErr := s.meta.ListFolderMessages(verifyCtx, owner, dest)
		if listErr != nil {
			wrapped := fmt.Errorf("verify copied message metadata at %q: %w", newRel, listErr)
			log.Printf("maildir orphan: copied file %s for message %d in %s remains after database error %v; verification failed: %v",
				newRel, m.ID, dest, err, listErr)
			return m, errors.Join(err, wrapped)
		}
		for _, row := range rows {
			if row.RelPath == newRel {
				copied := row
				copied.OwnerEmail = owner
				copied.Folder = dest
				if copied.SizeBytes == 0 {
					copied.SizeBytes = size
				}
				if copied.Flags == nil {
					copied.Flags = append([]string{}, m.Flags...)
				}
				return copied, nil
			}
		}
		if purgeErr := s.files.Purge(owner, newRel); purgeErr != nil {
			wrapped := fmt.Errorf("remove copied maildir path %q after insert failure: %w", newRel, purgeErr)
			log.Printf("maildir orphan: copied file %s for message %d in %s remains after database error %v: %v",
				newRel, m.ID, dest, err, purgeErr)
			return m, errors.Join(err, wrapped)
		}
		return m, err
	}
	copied := m
	copied.ID = int64(uid)
	copied.OwnerEmail = owner
	copied.Folder = dest
	copied.RelPath = newRel
	copied.SizeBytes = size
	return copied, nil
}

func (s *Service) Delete(ctx context.Context, owner string, m store.MessageMeta) error {
	stagedRel, err := s.files.StageRemove(owner, m.RelPath)
	if err != nil {
		return err
	}
	if err := s.meta.DeleteMessageRow(ctx, owner, m.ID, m.RelPath); err != nil {
		verifyCtx, cancel := compensationContext(ctx)
		latest, getErr := s.meta.GetMessageByUID(verifyCtx, owner, m.ID)
		cancel()
		if errors.Is(getErr, store.ErrMessageNotFound) {
			return s.purgeStaged(owner, m.ID, stagedRel)
		}
		restoreRel := m.RelPath
		if getErr == nil && latest.RelPath != "" {
			restoreRel = latest.RelPath
		}
		if getErr != nil {
			log.Printf("mailstore: message %d delete verification failed after database error %v: %v", m.ID, err, getErr)
		}
		if restoreRel != stagedRel {
			if restoreErr := s.files.MovePath(owner, stagedRel, restoreRel); restoreErr != nil {
				wrapped := fmt.Errorf("restore staged maildir path %q after delete: %w", restoreRel, restoreErr)
				log.Printf("mailstore: message %d delete compensation failed after database error %v: %v", m.ID, err, wrapped)
				return errors.Join(err, wrapped)
			}
		}
		return err
	}
	return s.purgeStaged(owner, m.ID, stagedRel)
}

func (s *Service) purgeStaged(owner string, id int64, stagedRel string) error {
	if err := s.files.Purge(owner, stagedRel); err != nil {
		log.Printf("maildir orphan: message %d for %s was deleted from the index but staged file %s remains: %v", id, owner, stagedRel, err)
		return errors.Join(ErrDeleteCleanup, fmt.Errorf("purge staged maildir path %q: %w", stagedRel, err))
	}
	return nil
}

func sameFlags(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for _, l := range left {
		found := false
		for _, r := range right {
			if strings.EqualFold(l, r) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}
