package store

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestStalePathErrorDetectsConditionalUpdateMiss(t *testing.T) {
	err := stalePathError(pgconn.NewCommandTag("UPDATE 0"), 7)
	if err == nil || !errors.Is(err, ErrMaildirPathChanged) {
		t.Fatalf("expected stale path error, got %v", err)
	}
	if err := stalePathError(pgconn.NewCommandTag("UPDATE 1"), 7); err != nil {
		t.Fatalf("expected successful update, got %v", err)
	}
}
