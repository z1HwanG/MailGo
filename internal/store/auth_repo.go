package store

import (
	"context"
	"crypto/subtle"
	"errors"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
)

// Settings keys stored in the settings table.
const (
	SettingRegistrationEnabled     = "registration_enabled"
	SettingRegistrationInvite      = "registration_invite_code"
	SettingRegistrationInviteLimit = "registration_invite_limit"
	SettingRegistrationInviteUsed  = "registration_invite_used"
	SettingRegistrationApproval    = "registration_approval"
	SettingRegistrationMaxUsers    = "registration_max_users"
)

const registrationLockKey int64 = 741986301

// Registration errors returned by atomic registration operations.
var (
	ErrInviteInvalid        = errors.New("邀请码不正确")
	ErrInviteExhausted      = errors.New("邀请码已用完")
	ErrInviteCodeGeneration = errors.New("无法生成新的邀请码，请重试")
	ErrUserLimit            = errors.New("注册用户数已达上限，请联系管理员")
	ErrEmailExists          = errors.New("该邮箱已被注册")
)

const inviteCodeMaxAttempts = 16

// GetSettings returns all key/value settings.
func (d *DB) GetSettings(ctx context.Context) (map[string]string, error) {
	rows, err := d.Pool.Query(ctx, `SELECT key, value FROM settings`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		out[k] = v
	}
	return out, rows.Err()
}

// SetSettings upserts multiple settings in one transaction.
func (d *DB) SetSettings(ctx context.Context, values map[string]string) error {
	tx, err := d.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	for k, v := range values {
		if _, err := tx.Exec(ctx, `INSERT INTO settings (key, value) VALUES ($1,$2)
			ON CONFLICT (key) DO UPDATE SET value=EXCLUDED.value`, k, v); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// CountUsers returns the total number of local accounts.
func (d *DB) CountUsers(ctx context.Context) (int, error) {
	var n int
	err := d.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM users`).Scan(&n)
	return n, err
}

// RegisterUser creates a self-registered account with the given status.
func (d *DB) RegisterUser(ctx context.Context, email, password, status string) error {
	email = strings.ToLower(strings.TrimSpace(email))
	if status == "" {
		status = "active"
	}
	tag, err := d.Pool.Exec(ctx, `INSERT INTO users (email, password_hash, is_admin, status) VALUES ($1,$2,false,$3)
		ON CONFLICT (email) DO NOTHING`, email, HashPassword(password), status)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrEmailExists
	}
	return nil
}

func settingValueTx(ctx context.Context, tx pgx.Tx, key string) (string, bool, error) {
	var value string
	err := tx.QueryRow(ctx, `SELECT value FROM settings WHERE key=$1`, key).Scan(&value)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	return value, err == nil, err
}

func nonNegativeSetting(value string) int {
	n, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil || n < 0 {
		return 0
	}
	return n
}

func inviteUsedAfterUpdate(oldCode string, oldUsed int, newCode string) int {
	if newCode == "" || newCode != oldCode {
		return 0
	}
	if oldUsed < 0 {
		return 0
	}
	return oldUsed
}

func generateDistinctInviteCode(currentCode string, generate func() (string, error)) (string, error) {
	currentCode = strings.TrimSpace(currentCode)
	for attempt := 0; attempt < inviteCodeMaxAttempts; attempt++ {
		code, err := generate()
		if err != nil {
			return "", err
		}
		code = strings.TrimSpace(code)
		if code != "" && code != currentCode {
			return code, nil
		}
	}
	return "", ErrInviteCodeGeneration
}

func checkInviteAccess(currentCode, suppliedCode string, limit, used int) error {
	if currentCode == "" {
		return nil
	}
	if subtle.ConstantTimeCompare([]byte(suppliedCode), []byte(currentCode)) != 1 {
		return ErrInviteInvalid
	}
	if limit > 0 && used >= limit {
		return ErrInviteExhausted
	}
	return nil
}

// UpdateRegistrationSettings saves registration restrictions while preserving invite usage
// when the invite code itself is unchanged.
func (d *DB) UpdateRegistrationSettings(ctx context.Context, inviteCode string, inviteLimit int, approval bool, maxUsers int) error {
	tx, err := d.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, registrationLockKey); err != nil {
		return err
	}
	oldCode, _, err := settingValueTx(ctx, tx, SettingRegistrationInvite)
	if err != nil {
		return err
	}
	oldUsedValue, _, err := settingValueTx(ctx, tx, SettingRegistrationInviteUsed)
	if err != nil {
		return err
	}
	used := inviteUsedAfterUpdate(oldCode, nonNegativeSetting(oldUsedValue), inviteCode)
	if inviteCode == "" {
		inviteLimit = 0
		used = 0
	}
	values := map[string]string{
		SettingRegistrationInvite:      inviteCode,
		SettingRegistrationInviteLimit: strconv.Itoa(inviteLimit),
		SettingRegistrationInviteUsed:  strconv.Itoa(used),
		SettingRegistrationApproval:    strconv.FormatBool(approval),
		SettingRegistrationMaxUsers:    strconv.Itoa(maxUsers),
	}
	for key, value := range values {
		if _, err := tx.Exec(ctx, `INSERT INTO settings (key, value) VALUES ($1,$2)
			ON CONFLICT (key) DO UPDATE SET value=EXCLUDED.value`, key, value); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// ReplaceInvitationCode atomically selects a new invite code different from the active one
// and resets its usage counter only after a distinct code has been chosen.
func (d *DB) ReplaceInvitationCode(ctx context.Context, inviteLimit int, generate func() (string, error)) (string, error) {
	tx, err := d.Pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, registrationLockKey); err != nil {
		return "", err
	}
	currentCode, _, err := settingValueTx(ctx, tx, SettingRegistrationInvite)
	if err != nil {
		return "", err
	}
	inviteCode, err := generateDistinctInviteCode(currentCode, generate)
	if err != nil {
		return "", err
	}
	for key, value := range map[string]string{
		SettingRegistrationInvite:      inviteCode,
		SettingRegistrationInviteLimit: strconv.Itoa(inviteLimit),
		SettingRegistrationInviteUsed:  "0",
	} {
		if _, err := tx.Exec(ctx, `INSERT INTO settings (key, value) VALUES ($1,$2)
			ON CONFLICT (key) DO UPDATE SET value=EXCLUDED.value`, key, value); err != nil {
			return "", err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return "", err
	}
	return inviteCode, nil
}

// RegisterUserWithInvite atomically validates registration limits, consumes one invite use
// only after the account insert succeeds, and commits all changes together.
func (d *DB) RegisterUserWithInvite(ctx context.Context, email, password, status, inviteCode string) error {
	email = strings.ToLower(strings.TrimSpace(email))
	inviteCode = strings.TrimSpace(inviteCode)
	if status == "" {
		status = "active"
	}
	hash := HashPassword(password)

	tx, err := d.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, registrationLockKey); err != nil {
		return err
	}
	currentInvite, _, err := settingValueTx(ctx, tx, SettingRegistrationInvite)
	if err != nil {
		return err
	}
	limitValue, _, err := settingValueTx(ctx, tx, SettingRegistrationInviteLimit)
	if err != nil {
		return err
	}
	usedValue, _, err := settingValueTx(ctx, tx, SettingRegistrationInviteUsed)
	if err != nil {
		return err
	}
	maxUsersValue, _, err := settingValueTx(ctx, tx, SettingRegistrationMaxUsers)
	if err != nil {
		return err
	}
	inviteLimit := nonNegativeSetting(limitValue)
	inviteUsed := nonNegativeSetting(usedValue)
	if err := checkInviteAccess(currentInvite, inviteCode, inviteLimit, inviteUsed); err != nil {
		return err
	}
	if maxUsers := nonNegativeSetting(maxUsersValue); maxUsers > 0 {
		var count int
		if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM users`).Scan(&count); err != nil {
			return err
		}
		if count >= maxUsers {
			return ErrUserLimit
		}
	}
	tag, err := tx.Exec(ctx, `INSERT INTO users (email, password_hash, is_admin, status) VALUES ($1,$2,false,$3)
		ON CONFLICT (email) DO NOTHING`, email, hash, status)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrEmailExists
	}
	if currentInvite != "" {
		if _, err := tx.Exec(ctx, `INSERT INTO settings (key, value) VALUES ($1,$2)
			ON CONFLICT (key) DO UPDATE SET value=EXCLUDED.value`,
			SettingRegistrationInviteUsed, strconv.Itoa(inviteUsed+1)); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// SetUserStatus changes an account status (active, pending, disabled).
func (d *DB) SetUserStatus(ctx context.Context, email, status string) error {
	email = strings.ToLower(strings.TrimSpace(email))
	return pgx.BeginFunc(ctx, d.Pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE users SET status=$2 WHERE email=$1`, email, status)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errors.New("用户不存在")
		}
		if status != "active" {
			return revokeWebSessionsByAccountTx(ctx, tx, email)
		}
		return nil
	})
}

// ListActiveUsers returns active mailbox addresses for the admin mailbox switcher.
func (d *DB) ListActiveUsers(ctx context.Context) ([]string, error) {
	rows, err := d.Pool.Query(ctx, `SELECT email FROM users WHERE status='active' ORDER BY email`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var email string
		if err := rows.Scan(&email); err != nil {
			return nil, err
		}
		out = append(out, email)
	}
	return out, rows.Err()
}

// UserStatus returns whether an account exists and its status.
func (d *DB) UserStatus(ctx context.Context, email string) (string, error) {
	var status string
	err := d.Pool.QueryRow(ctx, `SELECT status FROM users WHERE email=$1`, strings.ToLower(strings.TrimSpace(email))).Scan(&status)
	return status, err
}

// UserIsAdmin reports whether an account currently has administrator privileges.
func (d *DB) UserIsAdmin(ctx context.Context, email string) (bool, error) {
	var isAdmin bool
	err := d.Pool.QueryRow(ctx, `SELECT is_admin FROM users WHERE email=$1`, strings.ToLower(strings.TrimSpace(email))).Scan(&isAdmin)
	return isAdmin, err
}

// SetDomainRegistration toggles self-registration for a domain.
func (d *DB) SetDomainRegistration(ctx context.Context, domain string, enabled bool) error {
	tag, err := d.Pool.Exec(ctx, `UPDATE domains SET registration_enabled=$2 WHERE name=$1`, strings.ToLower(strings.TrimSpace(domain)), enabled)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errors.New("域名不存在")
	}
	return nil
}

// RegistrationDomain describes a configured domain and whether self-registration is open on it.
type RegistrationDomain struct {
	Name                string `json:"name"`
	RegistrationEnabled bool   `json:"registration_enabled"`
}

// ListRegistrationDomains returns all configured domains with their registration status.
func (d *DB) ListRegistrationDomains(ctx context.Context) ([]RegistrationDomain, error) {
	rows, err := d.Pool.Query(ctx, `SELECT name, registration_enabled FROM domains ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []RegistrationDomain{}
	for rows.Next() {
		var item RegistrationDomain
		if err := rows.Scan(&item.Name, &item.RegistrationEnabled); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// DomainRegistrationEnabled reports whether a domain exists and allows registration.
func (d *DB) DomainRegistrationEnabled(ctx context.Context, domain string) (bool, error) {
	var enabled bool
	err := d.Pool.QueryRow(ctx, `SELECT registration_enabled FROM domains WHERE name=$1`, strings.ToLower(strings.TrimSpace(domain))).Scan(&enabled)
	if err != nil {
		return false, errors.New("该域名未开放注册")
	}
	return enabled, nil
}

// SetDomainDKIM stores the DKIM selector and private key PEM for a domain.
func (d *DB) SetDomainDKIM(ctx context.Context, domain, selector, privateKeyPEM string) error {
	tag, err := d.Pool.Exec(ctx, `UPDATE domains SET dkim_selector=$2, dkim_private_key=$3 WHERE name=$1`,
		strings.ToLower(strings.TrimSpace(domain)), selector, privateKeyPEM)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errors.New("域名不存在")
	}
	return nil
}

// GetDomainDKIM returns the stored DKIM selector and private key for a domain.
func (d *DB) GetDomainDKIM(ctx context.Context, domain string) (string, string, error) {
	var selector, pem string
	err := d.Pool.QueryRow(ctx, `SELECT dkim_selector, dkim_private_key FROM domains WHERE name=$1`,
		strings.ToLower(strings.TrimSpace(domain))).Scan(&selector, &pem)
	return selector, pem, err
}
