package store

import (
	"strings"
	"testing"
)

func TestFolderMessageWhereEscapesLiteralWildcardsAndExcludesRelPath(t *testing.T) {
	where, args := folderMessageWhere("alice@example.com", "INBOX", MessageFilter{
		Query: ` 50%_off\report `,
	})
	if strings.Contains(where, "relpath") {
		t.Fatalf("search condition must not match internal relpath: %s", where)
	}
	if !strings.Contains(where, `subject ILIKE $3 ESCAPE E'\\'`) ||
		!strings.Contains(where, `sender ILIKE $3 ESCAPE E'\\'`) {
		t.Fatalf("search condition does not use escaped subject/sender matching: %s", where)
	}
	if len(args) != 3 {
		t.Fatalf("argument count = %d, want 3", len(args))
	}
	if got, want := args[2], `%50\%\_off\\report%`; got != want {
		t.Fatalf("search pattern = %q, want %q", got, want)
	}
}

func TestFolderMessageWhereOmitsSearchConditionForBlankQuery(t *testing.T) {
	where, args := folderMessageWhere("alice@example.com", "INBOX", MessageFilter{Query: " \t "})
	if strings.Contains(where, "ILIKE") {
		t.Fatalf("blank query unexpectedly produced search condition: %s", where)
	}
	if len(args) != 2 {
		t.Fatalf("argument count = %d, want 2", len(args))
	}
}
