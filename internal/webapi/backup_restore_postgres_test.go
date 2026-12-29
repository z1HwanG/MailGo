package webapi

import (
	"context"
	cryptorand "crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/z1HwanG/MailGo/internal/backup"
	"github.com/z1HwanG/MailGo/internal/config"
	"github.com/z1HwanG/MailGo/internal/dkim"
	"github.com/z1HwanG/MailGo/internal/maildir"
	"github.com/z1HwanG/MailGo/internal/store"
)

func newIsolatedBackupSchemaDB(t *testing.T, ctx context.Context, dsn, prefix string) *store.DB {
	t.Helper()
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("connect admin pool: %v", err)
	}
	var suffix [6]byte
	if _, err := cryptorand.Read(suffix[:]); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	schema := prefix + "_" + hex.EncodeToString(suffix[:])
	quoted := pgx.Identifier{schema}.Sanitize()
	// Require pg_trgm to be available in public so schema cleanup never owns or drops the extension.
	if _, err := admin.Exec(ctx, `CREATE EXTENSION IF NOT EXISTS pg_trgm`); err != nil {
		admin.Close()
		t.Skipf("cannot ensure pg_trgm extension in public schema: %v", err)
	}
	var extensionSchema string
	if err := admin.QueryRow(ctx, `SELECT n.nspname FROM pg_extension e JOIN pg_namespace n ON n.oid = e.extnamespace WHERE e.extname = 'pg_trgm'`).Scan(&extensionSchema); err != nil || extensionSchema != "public" {
		admin.Close()
		t.Skipf("pg_trgm must be installed in public schema for isolated restore test (schema=%q err=%v)", extensionSchema, err)
	}
	if _, err := admin.Exec(ctx, `CREATE SCHEMA `+quoted); err != nil {
		admin.Close()
		t.Fatalf("create schema %s: %v", schema, err)
	}
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, _ = admin.Exec(cleanupCtx, `DROP SCHEMA IF EXISTS `+quoted+` CASCADE`)
		admin.Close()
	})

	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("parse test DSN: %v", err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema + ",public"
	cfg.MaxConns = 4
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatalf("connect schema pool: %v", err)
	}
	t.Cleanup(pool.Close)
	db := &store.DB{Pool: pool}
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate schema %s: %v", schema, err)
	}
	return db
}

func TestEncryptedBackupRestorePostgres(t *testing.T) {
	dsn := os.Getenv("MAILGO_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set MAILGO_TEST_DATABASE_URL to a disposable PostgreSQL database to run this test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	srcDB := newIsolatedBackupSchemaDB(t, ctx, dsn, "brs")
	tgtDB := newIsolatedBackupSchemaDB(t, ctx, dsn, "brt")

	var suffix [5]byte
	if _, err := cryptorand.Read(suffix[:]); err != nil {
		t.Fatal(err)
	}
	tag := hex.EncodeToString(suffix[:])
	domain := "restore-" + tag + ".example"
	email := "alice@" + domain
	const loginPassword = "RestorePass123"
	selector := "sel" + tag

	pemText, pubTXT, err := dkim.GenerateKey(2048)
	if err != nil {
		t.Fatalf("generate test DKIM key: %v", err)
	}
	if err := srcDB.AddDomain(ctx, domain); err != nil {
		t.Fatalf("add source domain: %v", err)
	}
	if err := srcDB.SetDomainDKIM(ctx, domain, selector, pemText); err != nil {
		t.Fatalf("set source DKIM key: %v", err)
	}
	if err := srcDB.AddUser(ctx, email, loginPassword, false); err != nil {
		t.Fatalf("add source user: %v", err)
	}
	srcMail := &maildir.Store{Root: t.TempDir()}
	subject := "Restored old message " + tag
	bodyMarker := "original body marker " + tag
	rawMessage := fmt.Sprintf(
		"From: Sender <sender@example.net>\r\nTo: %s\r\nSubject: %s\r\nDate: Mon, 01 Jan 2026 00:00:00 +0000\r\nMessage-ID: <%s@example.net>\r\n\r\n%s\r\n",
		email, subject, tag, bodyMarker)
	srcRel, _, err := srcMail.Deliver(email, "INBOX", strings.NewReader(rawMessage))
	if err != nil {
		t.Fatalf("deliver source maildir message: %v", err)
	}
	backupDir := t.TempDir()
	const encryptionKey = "correct horse battery staple restore key"
	srcBackups := &backup.Service{Dir: backupDir, Maildir: srcMail.Root, Export: srcDB, EncryptionKey: encryptionKey}
	info, err := srcBackups.Create(ctx)
	if err != nil {
		t.Fatalf("create encrypted backup: %v", err)
	}
	if !info.Encrypted || !strings.HasSuffix(info.Name, backup.EncryptedArchiveSuffix) {
		t.Fatalf("backup info = %+v, want encrypted archive", info)
	}

	tgtMail := &maildir.Store{Root: t.TempDir()}
	tgtBackups := &backup.Service{Dir: backupDir, Maildir: tgtMail.Root, Export: tgtDB, EncryptionKey: encryptionKey}
	dkimMgr := dkim.NewManager(nil, func(domain string) (string, string, error) {
		return tgtDB.GetDomainDKIM(ctx, domain)
	})
	const adminToken = "restore-admin-token"
	srv := New(config.Config{
		Hostname:     "mail.restore.test",
		DataDir:      t.TempDir(),
		MaildirRoot:  tgtMail.Root,
		BackupDir:    backupDir,
		AdminToken:   adminToken,
		AdminTokens:  []string{adminToken},
		DKIMDomain:   domain,
		DKIMSelector: selector,
	}, tgtDB, tgtMail, tgtBackups, nil, dkimMgr)
	handler := srv.Handler()

	adminRequest := func(method, path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, nil)
		req.Header.Set("Authorization", "Bearer "+adminToken)
		req.Header.Set("X-Requested-With", "XMLHttpRequest")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	verifyRec := adminRequest(http.MethodPost, "/api/admin/backups/"+info.Name+"/verify")
	if verifyRec.Code != http.StatusOK || !strings.Contains(verifyRec.Body.String(), `"ok":true`) {
		t.Fatalf("verify via Handler status=%d body=%s", verifyRec.Code, verifyRec.Body.String())
	}
	restoreRec := adminRequest(http.MethodPost, "/api/admin/backups/"+info.Name+"/restore")
	if restoreRec.Code != http.StatusOK {
		t.Fatalf("restore via Handler status=%d body=%s", restoreRec.Code, restoreRec.Body.String())
	}
	var restoreBody map[string]any
	if err := json.Unmarshal(restoreRec.Body.Bytes(), &restoreBody); err != nil {
		t.Fatalf("decode restore response: %v body=%s", err, restoreRec.Body.String())
	}
	if ok, _ := restoreBody["ok"].(bool); !ok {
		t.Fatalf("restore response not ok: %s", restoreRec.Body.String())
	}
	if restoredUsers, _ := restoreBody["restored_users"].(float64); restoredUsers != 1 {
		t.Fatalf("restored_users = %v, want 1; body=%s", restoreBody["restored_users"], restoreRec.Body.String())
	}

	// Source schema and source Maildir remain untouched by the restore into the empty target.
	if _, _, err := srcDB.GetDomainDKIM(ctx, domain); err != nil {
		t.Fatalf("source DKIM row changed: %v", err)
	}
	if _, _, err := srcDB.CheckUserCredentials(ctx, email, loginPassword); err != nil {
		t.Fatalf("source user credentials changed: %v", err)
	}
	srcFile, err := srcMail.Open(email, srcRel)
	if err != nil {
		t.Fatalf("source Maildir message missing after restore: %v", err)
	}
	srcContent, err := io.ReadAll(srcFile)
	_ = srcFile.Close()
	if err != nil || !strings.Contains(string(srcContent), bodyMarker) {
		t.Fatalf("source Maildir message changed after restore: err=%v", err)
	}

	// Restored account can log in through the real Handler.
	loginReq := httptest.NewRequest(http.MethodPost, "/api/login",
		strings.NewReader(fmt.Sprintf(`{"email":%q,"password":%q}`, email, loginPassword)))
	loginReq.Header.Set("Content-Type", "application/json")
	loginReq.Header.Set("X-Requested-With", "XMLHttpRequest")
	loginReq.RemoteAddr = "10.0.0.1:1234"
	loginRec := httptest.NewRecorder()
	handler.ServeHTTP(loginRec, loginReq)
	if loginRec.Code != http.StatusOK {
		t.Fatalf("restored login status=%d body=%s", loginRec.Code, loginRec.Body.String())
	}
	var sessionCookie *http.Cookie
	for _, cookie := range loginRec.Result().Cookies() {
		if cookie.Name == "session" {
			sessionCookie = cookie
			break
		}
	}
	if sessionCookie == nil || sessionCookie.Value == "" {
		t.Fatal("restored login did not issue a session cookie")
	}

	// Restored old message is listed and readable with the restored session.
	listReq := httptest.NewRequest(http.MethodGet, "/api/messages?folder=INBOX", nil)
	listReq.AddCookie(sessionCookie)
	listRec := httptest.NewRecorder()
	handler.ServeHTTP(listRec, listReq)
	if listRec.Code != http.StatusOK || !strings.Contains(listRec.Body.String(), subject) {
		t.Fatalf("restored message list status=%d body=%s", listRec.Code, listRec.Body.String())
	}
	var listed struct {
		Messages []struct {
			ID      uint32 `json:"id"`
			Subject string `json:"subject"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(listRec.Body.Bytes(), &listed); err != nil {
		t.Fatalf("decode restored message list: %v", err)
	}
	var messageID uint32
	for _, message := range listed.Messages {
		if message.Subject == subject {
			messageID = message.ID
			break
		}
	}
	if messageID == 0 {
		t.Fatalf("restored message %q not found in list: %s", subject, listRec.Body.String())
	}
	getReq := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/messages/%d", messageID), nil)
	getReq.AddCookie(sessionCookie)
	getRec := httptest.NewRecorder()
	handler.ServeHTTP(getRec, getReq)
	if getRec.Code != http.StatusOK || !strings.Contains(getRec.Body.String(), bodyMarker) {
		t.Fatalf("restored message read status=%d body=%s", getRec.Code, getRec.Body.String())
	}

	// Restored per-domain DKIM key is selected and signs successfully with the original key.
	restoredSelector, restoredPEM, err := tgtDB.GetDomainDKIM(ctx, domain)
	if err != nil {
		t.Fatalf("read restored DKIM key: %v", err)
	}
	if restoredSelector != selector || restoredPEM != pemText {
		t.Fatalf("restored DKIM key mismatch: selector=%q pem_match=%v", restoredSelector, restoredPEM == pemText)
	}
	restoredMgr := dkim.NewManager(nil, func(domain string) (string, string, error) {
		return tgtDB.GetDomainDKIM(ctx, domain)
	})
	dkimRaw := []byte(fmt.Sprintf(
		"From: %s\r\nTo: bob@example.net\r\nSubject: restored dkim check\r\nDate: Mon, 01 Jan 2026 00:00:00 +0000\r\n\r\nhello\r\n", email))
	signed, err := restoredMgr.Sign(dkimRaw, domain)
	if err != nil {
		t.Fatalf("sign with restored per-domain DKIM key: %v", err)
	}
	signedText := string(signed)
	if !strings.Contains(signedText, "DKIM-Signature:") || !strings.Contains(signedText, "d="+domain+";") || !strings.Contains(signedText, "s="+selector+";") {
		t.Fatalf("restored DKIM signature missing expected domain/selector: %s", signedText)
	}
	pubSelector, restoredPubTXT, err := restoredMgr.PublicKeyFor(domain)
	if err != nil || pubSelector != selector || restoredPubTXT != pubTXT {
		t.Fatalf("restored DKIM public key = selector %q txt_match=%v err=%v", pubSelector, restoredPubTXT == pubTXT, err)
	}
}
