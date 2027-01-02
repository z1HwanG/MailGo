package webapi

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/z1HwanG/MailGo/internal/config"
	"github.com/z1HwanG/MailGo/internal/maildir"
	"github.com/z1HwanG/MailGo/internal/store"
)

func TestWebmailSessionIntegrationPostgres(t *testing.T) {
	dsn := os.Getenv("MAILGO_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set MAILGO_TEST_DATABASE_URL to a disposable PostgreSQL database to run this test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	db := newIsolatedBackupSchemaDB(t, ctx, dsn, "websess")
	mail := &maildir.Store{Root: t.TempDir()}
	cfg := config.Config{Hostname: "mail.test", MaildirRoot: mail.Root, DataDir: t.TempDir()}
	newServer := func() *Server { return New(cfg, db, mail, nil, nil, nil) }
	h := newServer().Handler()

	request := func(h http.Handler, method, path, cookie, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.RemoteAddr = "10.0.0.1:1234"
		req.Header.Set("X-Requested-With", "XMLHttpRequest")
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		if cookie != "" {
			req.AddCookie(&http.Cookie{Name: "session", Value: cookie})
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	expect := func(rec *httptest.ResponseRecorder, want int, what string) {
		if rec.Code != want {
			t.Fatalf("%s: status=%d want %d body=%s", what, rec.Code, want, rec.Body.String())
		}
	}
	cookie := func(rec *httptest.ResponseRecorder) *http.Cookie {
		for _, c := range rec.Result().Cookies() {
			if c.Name == "session" {
				if c.Value == "" || !c.HttpOnly || c.Path != "/" || c.SameSite != http.SameSiteLaxMode || c.MaxAge != 7*24*3600 {
					t.Fatalf("session cookie attributes: httpOnly=%v path=%q sameSite=%v maxAge=%d", c.HttpOnly, c.Path, c.SameSite, c.MaxAge)
				}
				return c
			}
		}
		t.Fatal("missing session cookie")
		return nil
	}
	login := func(h http.Handler, email, password string) *http.Cookie {
		rec := request(h, http.MethodPost, "/api/login", "", fmt.Sprintf(`{"email":%q,"password":%q}`, email, password))
		expect(rec, http.StatusOK, "login "+email)
		return cookie(rec)
	}
	checkMe := func(h http.Handler, c *http.Cookie, want int, email string) {
		rec := request(h, http.MethodGet, "/api/me", c.Value, "")
		if rec.Code != want || (want == http.StatusOK && !strings.Contains(rec.Body.String(), fmt.Sprintf(`"email":%q`, email))) {
			t.Fatalf("GET /api/me: status=%d want %d email=%q body=%s", rec.Code, want, email, rec.Body.String())
		}
	}

	if err := db.AddDomain(ctx, "example.com"); err != nil {
		t.Fatal(err)
	}
	if err := db.SetDomainRegistration(ctx, "example.com", true); err != nil {
		t.Fatal(err)
	}
	reg := request(h, http.MethodPost, "/api/register", "", `{"email":"alice@example.com","password":"alice-pass-123"}`)
	expect(reg, http.StatusOK, "register alice")
	aliceReg := cookie(reg)
	digest := sha256.Sum256([]byte(aliceReg.Value))
	var stored []byte
	var row string
	if err := db.Pool.QueryRow(ctx, `SELECT token_hash, row_to_json(ws)::text FROM web_sessions ws WHERE token_hash=$1`, digest[:]).Scan(&stored, &row); err != nil {
		t.Fatal(err)
	}
	if string(stored) != string(digest[:]) || strings.Contains(row, aliceReg.Value) {
		t.Fatal("session token must be stored only as a SHA-256 digest")
	}
	checkMe(newServer().Handler(), aliceReg, http.StatusOK, "alice@example.com")

	aliceOther := login(h, "alice@example.com", "alice-pass-123")
	expect(request(h, http.MethodPost, "/api/password", aliceReg.Value, `{"old_password":"alice-pass-123","new_password":"alice-new-456"}`), http.StatusOK, "change password")
	checkMe(h, aliceReg, http.StatusOK, "alice@example.com")
	checkMe(h, aliceOther, http.StatusUnauthorized, "")
	aliceNew := login(h, "alice@example.com", "alice-new-456")
	expired := sha256.Sum256([]byte(aliceNew.Value))
	if _, err := db.Pool.Exec(ctx, `UPDATE web_sessions SET expires_at=now()-interval '1 second' WHERE token_hash=$1`, expired[:]); err != nil {
		t.Fatal(err)
	}
	checkMe(h, aliceNew, http.StatusUnauthorized, "")
	expect(request(h, http.MethodPost, "/api/logout", aliceReg.Value, ""), http.StatusOK, "logout")
	checkMe(h, aliceReg, http.StatusUnauthorized, "")

	if err := db.AddUser(ctx, "admin@example.com", "admin-pass-123", true); err != nil {
		t.Fatal(err)
	}
	if err := db.AddUser(ctx, "bob@example.com", "bob-pass-123", false); err != nil {
		t.Fatal(err)
	}
	admin1 := login(h, "admin@example.com", "admin-pass-123")
	admin2 := login(h, "admin@example.com", "admin-pass-123")
	bob1 := login(h, "bob@example.com", "bob-pass-123")
	expect(request(h, http.MethodPost, "/api/switch-mailbox", bob1.Value, `{"email":"alice@example.com"}`), http.StatusForbidden, "non-admin switch")
	expect(request(h, http.MethodPost, "/api/switch-mailbox", admin1.Value, `{"email":"bob@example.com"}`), http.StatusOK, "admin switch")
	checkMe(h, admin1, http.StatusOK, "bob@example.com")
	checkMe(newServer().Handler(), admin1, http.StatusOK, "bob@example.com")
	expect(request(h, http.MethodPatch, "/api/admin/users/bob@example.com", admin1.Value, `{"password":"bob-new-456"}`), http.StatusOK, "admin reset bob")
	checkMe(h, bob1, http.StatusUnauthorized, "")
	checkMe(h, admin1, http.StatusOK, "admin@example.com")
	bob2 := login(h, "bob@example.com", "bob-new-456")
	expect(request(h, http.MethodPost, "/api/switch-mailbox", admin1.Value, `{"email":"bob@example.com"}`), http.StatusOK, "switch to bob")
	expect(request(h, http.MethodPatch, "/api/admin/users/bob@example.com", admin1.Value, `{"is_admin":true}`), http.StatusOK, "promote bob")
	checkMe(h, bob2, http.StatusUnauthorized, "")
	checkMe(h, admin1, http.StatusOK, "admin@example.com")
	expect(request(h, http.MethodPatch, "/api/admin/users/admin@example.com", admin1.Value, `{"password":"admin-new-456"}`), http.StatusOK, "admin self reset")
	checkMe(h, admin1, http.StatusOK, "admin@example.com")
	checkMe(h, admin2, http.StatusUnauthorized, "")
	bob3 := login(h, "bob@example.com", "bob-new-456")
	expect(request(h, http.MethodPost, "/api/switch-mailbox", admin1.Value, `{"email":"bob@example.com"}`), http.StatusOK, "switch to bob")
	expect(request(h, http.MethodPatch, "/api/admin/users/bob@example.com", admin1.Value, `{"status":"disabled"}`), http.StatusOK, "disable bob")
	checkMe(h, bob3, http.StatusUnauthorized, "")
	checkMe(h, admin1, http.StatusOK, "admin@example.com")
	expect(request(h, http.MethodPatch, "/api/admin/users/bob@example.com", admin1.Value, `{"status":"active"}`), http.StatusOK, "re-enable bob")
	checkMe(h, bob3, http.StatusUnauthorized, "")
	bob4 := login(h, "bob@example.com", "bob-new-456")
	expect(request(h, http.MethodPost, "/api/switch-mailbox", admin1.Value, `{"email":"bob@example.com"}`), http.StatusOK, "switch to bob")
	expect(request(h, http.MethodDelete, "/api/admin/users/bob@example.com", admin1.Value, ""), http.StatusOK, "delete bob")
	checkMe(h, bob4, http.StatusUnauthorized, "")
	checkMe(h, admin1, http.StatusOK, "admin@example.com")

	failReg := &Server{cfg: cfg, db: db, mail: mail, sess: newDBSessions(&store.DB{})}
	regFail := request(failReg.Handler(), http.MethodPost, "/api/register", "", `{"email":"carol@example.com","password":"carol-pass-123"}`)
	expect(regFail, http.StatusOK, "register with unavailable session store")
	if !strings.Contains(regFail.Body.String(), `"ok":true`) || !strings.Contains(regFail.Body.String(), `"logged_in":false`) {
		t.Fatalf("registration success was misreported: %s", regFail.Body.String())
	}
	checkMe(h, login(h, "carol@example.com", "carol-pass-123"), http.StatusOK, "carol@example.com")

	broken := &Server{cfg: cfg, db: db, mail: mail, sess: newDBSessions(&store.DB{})}
	rec := request(broken.Handler(), http.MethodGet, "/api/me", admin1.Value, "")
	expect(rec, http.StatusServiceUnavailable, "session store unavailable")
	if strings.Contains(rec.Body.String(), admin1.Value) {
		t.Fatal("session error response leaked token")
	}
}
