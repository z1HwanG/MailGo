package imapsrv

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/z1HwanG/MailGo/internal/maildir"
	"github.com/z1HwanG/MailGo/internal/mailstore"
	"github.com/z1HwanG/MailGo/internal/store"
)

func TestPersistFlagsReturnsErrorWithoutDBWhenRenameRequired(t *testing.T) {
	db := &store.DB{Pool: &pgxpool.Pool{}}
	mail := &maildir.Store{Root: t.TempDir()}
	s := &Server{
		db:       db,
		mail:     mail,
		messages: mailstore.New(db, mail),
	}
	rel, _, err := s.mail.Deliver("alice@example.com", "INBOX", strings.NewReader("Subject: hi\r\n\r\nhello"))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.mail.Remove("alice@example.com", rel); err != nil {
		t.Fatal(err)
	}

	err = s.persistFlags(context.Background(), "alice@example.com", store.MessageMeta{ID: 42, RelPath: rel}, []string{`\Seen`})
	if err == nil {
		t.Fatal("expected persistFlags to fail for missing source file")
	}
	if errors.Is(err, store.ErrMaildirPathChanged) {
		t.Fatal("DB must not be touched when Maildir sync fails")
	}
}
