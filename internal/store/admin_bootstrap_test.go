package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type fakeBootstrapUser struct {
	email   string
	hash    string
	isAdmin bool
	status  string
}

type fakeBootstrapState struct {
	mu        sync.Mutex
	settings  map[string]string
	users     []fakeBootstrapUser
	mailboxes map[string]uint32
	failInbox error
}

func newFakeBootstrapState() *fakeBootstrapState {
	return &fakeBootstrapState{
		settings:  map[string]string{},
		mailboxes: map[string]uint32{},
	}
}

func (s *fakeBootstrapState) begin(context.Context) (pgx.Tx, error) {
	return &fakeBootstrapTx{state: s}, nil
}

type fakeBootstrapTx struct {
	pgx.Tx
	state     *fakeBootstrapState
	locked    bool
	closed    bool
	settings  map[string]string
	users     []fakeBootstrapUser
	mailboxes map[string]uint32
}

func (tx *fakeBootstrapTx) acquireLock() {
	tx.state.mu.Lock()
	tx.locked = true
	tx.settings = make(map[string]string, len(tx.state.settings))
	for k, v := range tx.state.settings {
		tx.settings[k] = v
	}
	tx.users = append([]fakeBootstrapUser(nil), tx.state.users...)
	tx.mailboxes = make(map[string]uint32, len(tx.state.mailboxes))
	for k, v := range tx.state.mailboxes {
		tx.mailboxes[k] = v
	}
}

func (tx *fakeBootstrapTx) Exec(_ context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	if strings.Contains(sql, "pg_advisory_xact_lock") {
		tx.acquireLock()
		return pgconn.NewCommandTag("SELECT 1"), nil
	}
	if !tx.locked {
		return pgconn.CommandTag{}, errors.New("fake transaction used before advisory lock")
	}
	switch {
	case strings.Contains(sql, "LOCK TABLE users"):
		return pgconn.NewCommandTag("LOCK TABLE"), nil
	case strings.Contains(sql, "INSERT INTO settings"):
		key, _ := args[0].(string)
		if _, ok := tx.settings[key]; !ok {
			tx.settings[key] = "1"
		}
		return pgconn.NewCommandTag("INSERT 0 1"), nil
	case strings.Contains(sql, "INSERT INTO users"):
		email, _ := args[0].(string)
		hash, _ := args[1].(string)
		for _, u := range tx.users {
			if u.email == email {
				return pgconn.CommandTag{}, fmt.Errorf("duplicate email %s", email)
			}
		}
		tx.users = append(tx.users, fakeBootstrapUser{email: email, hash: hash, isAdmin: true, status: "active"})
		return pgconn.NewCommandTag("INSERT 0 1"), nil
	case strings.Contains(sql, "INSERT INTO mailboxes"):
		if tx.state.failInbox != nil {
			return pgconn.CommandTag{}, tx.state.failInbox
		}
		owner, _ := args[0].(string)
		uid, _ := args[1].(uint32)
		key := owner + "|INBOX"
		if _, ok := tx.mailboxes[key]; !ok {
			tx.mailboxes[key] = uid
		}
		return pgconn.NewCommandTag("INSERT 0 1"), nil
	default:
		return pgconn.CommandTag{}, fmt.Errorf("unexpected exec: %s", sql)
	}
}

func (tx *fakeBootstrapTx) QueryRow(_ context.Context, sql string, args ...any) pgx.Row {
	if !tx.locked {
		return fakeBootstrapRow{err: errors.New("fake transaction used before advisory lock")}
	}
	switch {
	case strings.Contains(sql, "FROM settings WHERE key"):
		key, _ := args[0].(string)
		_, exists := tx.settings[key]
		return fakeBootstrapRow{scan: func(dest ...any) error {
			*(dest[0].(*bool)) = exists
			return nil
		}}
	case strings.Contains(sql, "SELECT EXISTS(SELECT 1 FROM users)"):
		exists := len(tx.users) > 0
		return fakeBootstrapRow{scan: func(dest ...any) error {
			*(dest[0].(*bool)) = exists
			return nil
		}}
	default:
		return fakeBootstrapRow{err: fmt.Errorf("unexpected query: %s", sql)}
	}
}

func (tx *fakeBootstrapTx) Commit(context.Context) error {
	if !tx.locked || tx.closed {
		return pgx.ErrTxClosed
	}
	tx.state.settings = tx.settings
	tx.state.users = append([]fakeBootstrapUser(nil), tx.users...)
	tx.state.mailboxes = tx.mailboxes
	tx.closed = true
	tx.state.mu.Unlock()
	return nil
}

func (tx *fakeBootstrapTx) Rollback(context.Context) error {
	if tx.locked && !tx.closed {
		tx.closed = true
		tx.state.mu.Unlock()
	}
	return nil
}

type fakeBootstrapRow struct {
	scan func(dest ...any) error
	err  error
}

func (r fakeBootstrapRow) Scan(dest ...any) error {
	if r.err != nil {
		return r.err
	}
	return r.scan(dest...)
}

func TestBootstrapAdminCreatesAdminAndInboxOnceOnEmptyDatabase(t *testing.T) {
	state := newFakeBootstrapState()
	ctx := context.Background()

	result, err := bootstrapAdminOnce(ctx, state.begin, " Admin@Example.COM ", "s3cret-pass")
	if err != nil {
		t.Fatalf("first bootstrap error = %v", err)
	}
	if result != BootstrapAdminCreated {
		t.Fatalf("first bootstrap result = %q, want %q", result, BootstrapAdminCreated)
	}
	if len(state.users) != 1 {
		t.Fatalf("users = %d, want 1", len(state.users))
	}
	user := state.users[0]
	if user.email != "admin@example.com" || !user.isAdmin || user.status != "active" {
		t.Fatalf("created user = %+v, want normalized active admin", user)
	}
	if !verifyPassword(user.hash, "s3cret-pass") {
		t.Fatal("created admin password hash does not verify")
	}
	if state.mailboxes["admin@example.com|INBOX"] == 0 {
		t.Fatal("INBOX mailbox was not created with the admin")
	}
	if state.settings[bootstrapAdminSettingKey] != "1" {
		t.Fatal("bootstrap initialization marker was not stored")
	}

	originalHash := user.hash
	result, err = bootstrapAdminOnce(ctx, state.begin, "admin@example.com", "different-password")
	if err != nil {
		t.Fatalf("second bootstrap error = %v", err)
	}
	if result != BootstrapAdminAlreadyInitialized {
		t.Fatalf("second bootstrap result = %q, want %q", result, BootstrapAdminAlreadyInitialized)
	}
	if len(state.users) != 1 || state.users[0].hash != originalHash {
		t.Fatal("restart recreated or changed the existing bootstrap admin")
	}
	if len(state.mailboxes) != 1 {
		t.Fatalf("mailboxes = %d, want 1", len(state.mailboxes))
	}
}

func TestBootstrapAdminSkipsExistingUsers(t *testing.T) {
	state := newFakeBootstrapState()
	state.users = []fakeBootstrapUser{{email: "owner@example.com", hash: "existing-hash", isAdmin: false, status: "active"}}

	result, err := bootstrapAdminOnce(context.Background(), state.begin, "admin@example.com", "s3cret-pass")
	if err != nil {
		t.Fatalf("bootstrap error = %v", err)
	}
	if result != BootstrapAdminExistingUsers {
		t.Fatalf("result = %q, want %q", result, BootstrapAdminExistingUsers)
	}
	if len(state.users) != 1 || state.users[0].email != "owner@example.com" || state.users[0].isAdmin {
		t.Fatalf("existing users were modified: %+v", state.users)
	}
	if len(state.mailboxes) != 0 {
		t.Fatalf("mailboxes = %d, want 0", len(state.mailboxes))
	}
	if state.settings[bootstrapAdminSettingKey] != "1" {
		t.Fatal("existing database was not marked as initialized")
	}
}

func TestBootstrapAdminDoesNotReactivateOrPromoteDisabledAdmin(t *testing.T) {
	state := newFakeBootstrapState()
	state.users = []fakeBootstrapUser{{email: "admin@example.com", hash: "original-hash", isAdmin: false, status: "disabled"}}

	result, err := bootstrapAdminOnce(context.Background(), state.begin, "admin@example.com", "s3cret-pass")
	if err != nil {
		t.Fatalf("bootstrap error = %v", err)
	}
	if result != BootstrapAdminExistingUsers {
		t.Fatalf("result = %q, want %q", result, BootstrapAdminExistingUsers)
	}
	user := state.users[0]
	if user.isAdmin || user.status != "disabled" || user.hash != "original-hash" {
		t.Fatalf("disabled/demoted admin was changed: %+v", user)
	}
	if len(state.mailboxes) != 0 {
		t.Fatalf("mailboxes = %d, want 0", len(state.mailboxes))
	}
}

func TestBootstrapAdminSkipsAfterAdminDeleted(t *testing.T) {
	state := newFakeBootstrapState()
	ctx := context.Background()
	if result, err := bootstrapAdminOnce(ctx, state.begin, "admin@example.com", "s3cret-pass"); err != nil || result != BootstrapAdminCreated {
		t.Fatalf("initial bootstrap = (%q, %v), want created", result, err)
	}

	// Simulate DeleteUser: remove the account and its mailboxes while keeping the marker.
	state.users = nil
	state.mailboxes = map[string]uint32{}

	result, err := bootstrapAdminOnce(ctx, state.begin, "admin@example.com", "s3cret-pass")
	if err != nil {
		t.Fatalf("bootstrap after deletion error = %v", err)
	}
	if result != BootstrapAdminAlreadyInitialized {
		t.Fatalf("result after deletion = %q, want %q", result, BootstrapAdminAlreadyInitialized)
	}
	if len(state.users) != 0 {
		t.Fatalf("deleted admin was recreated: %+v", state.users)
	}
	if len(state.mailboxes) != 0 {
		t.Fatalf("INBOX was recreated for deleted admin: %+v", state.mailboxes)
	}
}

func TestBootstrapAdminLeavesEmptyDatabaseUnmarkedWithoutCredentials(t *testing.T) {
	state := newFakeBootstrapState()
	ctx := context.Background()

	for _, creds := range [][2]string{{"", ""}, {"admin@example.com", ""}, {"", "s3cret-pass"}} {
		result, err := bootstrapAdminOnce(ctx, state.begin, creds[0], creds[1])
		if err != nil {
			t.Fatalf("bootstrap without credentials error = %v", err)
		}
		if result != BootstrapAdminNotConfigured {
			t.Fatalf("bootstrap without credentials result = %q, want %q", result, BootstrapAdminNotConfigured)
		}
	}
	if len(state.settings) != 0 {
		t.Fatalf("empty database was marked initialized without credentials: %+v", state.settings)
	}
	if len(state.users) != 0 {
		t.Fatalf("users = %d, want 0", len(state.users))
	}

	result, err := bootstrapAdminOnce(ctx, state.begin, "admin@example.com", "s3cret-pass")
	if err != nil {
		t.Fatalf("later bootstrap error = %v", err)
	}
	if result != BootstrapAdminCreated {
		t.Fatalf("later bootstrap result = %q, want %q", result, BootstrapAdminCreated)
	}
}

func TestBootstrapAdminMarksExistingUsersWithoutCredentials(t *testing.T) {
	state := newFakeBootstrapState()
	state.users = []fakeBootstrapUser{{email: "owner@example.com", hash: "existing-hash", isAdmin: false, status: "active"}}
	ctx := context.Background()

	result, err := bootstrapAdminOnce(ctx, state.begin, "", "")
	if err != nil {
		t.Fatalf("bootstrap without credentials error = %v", err)
	}
	if result != BootstrapAdminExistingUsers {
		t.Fatalf("result = %q, want %q", result, BootstrapAdminExistingUsers)
	}
	if state.settings[bootstrapAdminSettingKey] != "1" {
		t.Fatal("existing database was not marked initialized")
	}

	result, err = bootstrapAdminOnce(ctx, state.begin, "admin@example.com", "s3cret-pass")
	if err != nil {
		t.Fatalf("bootstrap after configuring credentials error = %v", err)
	}
	if result != BootstrapAdminAlreadyInitialized {
		t.Fatalf("result after configuring credentials = %q, want %q", result, BootstrapAdminAlreadyInitialized)
	}
	if len(state.users) != 1 || state.users[0].email != "owner@example.com" {
		t.Fatalf("existing users were modified: %+v", state.users)
	}
}

func TestBootstrapAdminConcurrentStartupCreatesSingleAdmin(t *testing.T) {
	state := newFakeBootstrapState()
	const workers = 8

	var wg sync.WaitGroup
	results := make(chan BootstrapAdminResult, workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result, err := bootstrapAdminOnce(context.Background(), state.begin, "admin@example.com", "s3cret-pass")
			results <- result
			errs <- err
		}()
	}
	wg.Wait()
	close(results)
	close(errs)

	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent bootstrap error = %v", err)
		}
	}
	created, already := 0, 0
	for result := range results {
		switch result {
		case BootstrapAdminCreated:
			created++
		case BootstrapAdminAlreadyInitialized:
			already++
		default:
			t.Fatalf("unexpected concurrent result %q", result)
		}
	}
	if created != 1 || already != workers-1 {
		t.Fatalf("results created=%d already=%d, want 1/%d", created, already, workers-1)
	}
	if len(state.users) != 1 || len(state.mailboxes) != 1 || state.settings[bootstrapAdminSettingKey] != "1" {
		t.Fatalf("unexpected final state users=%d mailboxes=%d settings=%v", len(state.users), len(state.mailboxes), state.settings)
	}
}

func TestBootstrapAdminRollsBackWhenInboxInsertFails(t *testing.T) {
	state := newFakeBootstrapState()
	ctx := context.Background()
	state.failInbox = errors.New("inbox insert failed")

	result, err := bootstrapAdminOnce(ctx, state.begin, "admin@example.com", "s3cret-pass")
	if err == nil || result != "" {
		t.Fatalf("bootstrap with failing INBOX = (%q, %v), want error", result, err)
	}
	if len(state.users) != 0 || len(state.mailboxes) != 0 || len(state.settings) != 0 {
		t.Fatalf("partial bootstrap was committed: users=%v mailboxes=%v settings=%v", state.users, state.mailboxes, state.settings)
	}

	state.failInbox = nil
	result, err = bootstrapAdminOnce(ctx, state.begin, "admin@example.com", "s3cret-pass")
	if err != nil || result != BootstrapAdminCreated {
		t.Fatalf("retry bootstrap = (%q, %v), want created", result, err)
	}
	if len(state.users) != 1 || len(state.mailboxes) != 1 || state.settings[bootstrapAdminSettingKey] != "1" {
		t.Fatalf("retry state incomplete: users=%d mailboxes=%d settings=%v", len(state.users), len(state.mailboxes), state.settings)
	}
}
