# Mail Server (Go)

## Architecture

- **Go single static binary** (`CGO_ENABLED=0`, `pgx` pure-Go driver).
- **Maildir on disk** holds message bodies and attachments; directories and Maildir filename flags (`:2,S` on Linux) carry folder and flag state. Streamed end to end, never buffered whole in memory.
- **PostgreSQL** is authoritative for accounts, domains, message index metadata and the persistent outbound queue. Connection pool is capped at 8.
- **Redis** is optional and treated as disposable coordination/cache infrastructure.
- **Outbound queue** persists spool files on disk and retries with exponential backoff; supports `RELAY_HOST` smarthost with STARTTLS and PLAIN auth.

## Current milestone (step 1)

Implemented and verified (`go test ./...`, Linux cross-compile):

- Env config (`DATABASE_URL` and `ADMIN_TOKEN` required).
- Maildir atomic `tmp -> fsync -> new` delivery, path traversal checks, seen-flag filename rename, unit tests.
- SMTP `:25` (local recipients only — never an open relay) and `:587` (AUTH PLAIN required, local or remote recipients). Messages stream to spool files, fan out to Maildir locally, and enqueue external recipients in PostgreSQL.
- Outbound worker (MX lookup or `RELAY_HOST` STARTTLS relay).
- Admin HTTP API (Bearer `ADMIN_TOKEN`): create user, create backup, list backups, download backup, verify SHA-256 checksums.
  - Backups are a single `.zip` written incrementally to `BACKUP_DIR`, containing `maildir/`, `database/core.json` (domains/users exported via SQL, no `pg_dump` dependency) and `manifest.json`.

## API quick reference

```bash
# Create a user
curl -X POST -H "Authorization: Bearer $ADMIN_TOKEN" -H "Content-Type: application/json" \
  -d '{"email":"alice@example.com","password":"secret"}' http://127.0.0.1:8080/api/admin/users

# Trigger and list backups
curl -X POST -H "Authorization: Bearer $ADMIN_TOKEN" http://127.0.0.1:8080/api/admin/backups
curl -H "Authorization: Bearer $ADMIN_TOKEN" http://127.0.0.1:8080/api/admin/backups
```

## Not yet implemented (next milestones)

Already added in milestone 2 (send/receive loop):

- **IMAP4rev1** on `:143` (STARTTLS) and `:993` (implicit TLS once certs are set), implementing LOGIN/AUTH PLAIN, SELECT, LIST, STATUS, APPEND, FETCH, STORE, SEARCH, EXPUNGE, COPY, MOVE and IDLE (polling every 5s). Message bodies stream from Maildir; UIDs map to PostgreSQL message row IDs.
- **Argon2id** password hashing (`internal/store/db.go`); password parameters are `t=1, m=64MiB, p=2` — note that on 2-core hosts keep login concurrency modest.
- **TLS**: set `TLS_CERT_PATH` and `TLS_KEY_PATH` to enable SMTP STARTTLS and IMAPS 993.
- **DKIM**: set `DKIM_PRIVATE_KEY_PATH` (RSA key, PKCS#1 or PKCS#8), optional `DKIM_DOMAIN` and `DKIM_SELECTOR` (default `default`) to sign outbound messages (`relaxed/relaxed`, RSA-SHA256).
- Authenticated submissions on `:587` now save a copy to the sender's `Sent` folder.

Remaining next milestones:

Done in milestone 3 (browser UI and management):

- Single embedded static web UI at `http://host:8080/` (`internal/webapi/static/`, no Node build step).
- Cookie session login (`/api/login`) backed by Argon2id user records.
- Webmail: folder navigation (INBOX/Sent/Drafts/Trash plus custom folders), message list with disk-to-PG reconciliation (`syncMaildir` scans Maildir and registers unindexed files so restored or dropped-in mail appears), plain-text reading (auto-marks `\Seen`), delete, and composing/sending (`/api/send` delivers locally, saves to `Sent`, queues remote recipients with DKIM signing if configured).
- Admin console tab (visible to admin accounts): create users (normal/admin), add domains, create/list/download/restore backups with one click. Restore verifies SHA-256 manifest first, restores accounts/domains and `maildir/` files, then rebuilds the message index from disk.
- First admin bootstrap: set `BOOTSTRAP_ADMIN_EMAIL` and `BOOTSTRAP_ADMIN_PASSWORD` in environment (wired into `deploy/docker-compose.yml`); on startup the user is created as admin if missing.

Done in milestone 4 (operations and deliverability):

- Scheduled backups: `BACKUP_INTERVAL` (default `24h`, `0` disables) runs an automatic backup at startup when the newest archive is older than the interval, and `BACKUP_KEEP` (default `7`, `0` keeps all) removes the oldest completed archives after each run.
- Inbound authentication: SMTP port 25 messages are checked with SPF, DKIM (RSA-SHA256) and DMARC alignment; an `Authentication-Results` header is prepended before local delivery and the verdict is logged and shown in the Webmail detail view. DMARC failures are annotated, not rejected, so operators can tune DNS first.
- Web attachments: compose supports multiple attachments via multipart upload (16 MiB total), received attachments are listed and downloadable from the Webmail detail view, and outbound MIME messages preserve filenames and binary content.

Done in milestone 5 (safe reading and repeatable deployment):

- HTML mail bodies are parsed alongside plain text. Webmail defaults to a sandboxed HTML view with a plain-text switch; scripts, forms, frames, event handlers and remote resources are blocked, so message content cannot access the MailGO session or load tracking pixels.
- Every push to `main` runs tests and a Linux amd64 build in GitHub Actions, uploads the workflow artifact, and refreshes the public `latest` GitHub Release binary.
- `deploy/update.sh` downloads the latest GitHub Release binary, checks its ELF header, atomically replaces the deployed binary, rebuilds the Compose service and waits for `/healthz`. It needs no GitHub token on the server.

Done in milestone 6 (full Webmail workbench and modern UI):

- Rich Webmail workflow: rich-text (`multipart/alternative` HTML + plain text) compose with formatting toolbar, Cc and Bcc (Bcc is stripped from delivered mail and kept only on the sender's Sent copy), Reply / Reply-all / Forward with quoted headers and `In-Reply-To`, and quick reply inline in the reader.
- Drafts and lifecycle: save drafts manually or automatically every 45s, reopen drafts from `Drafts`, soft-delete into `Trash` first and permanently delete on second delete or from `Trash`.
- Organization and search: star (`\Flagged`), read/unread toggles, move to folder, custom folder create/delete, batch actions, pagination, folder unread/total badges, unread/starred quick views, and keyword search over subject/sender with plain-text previews and attachment badges.
- Consistency and safety: Maildir filename flags (`:2,S`, `F`) and database `relpath`/flags stay in sync across Web and IMAP; `AddUser` fails on duplicates instead of silently ignoring; `BOOTSTRAP_ADMIN_*` never resets an existing password; CSRF header protection on `/api/*` state-changing requests (with Bearer `ADMIN_TOKEN` bypass for non-browser clients).
- Account and admin console: users can change their own password and see storage usage/quota. The admin console has five tabs — Overview (stats, TLS/DKIM/relay/backup status, client ports), Users (create, reset password, toggle admin, adjust quota, delete with self-protection), Domains & DNS (add/delete domains plus copyable MX/SPF/DKIM/DMARC records), Outbound Queue (pending/failed/delivered counters, retry, delete), and Backups (create, download, SHA-256 verify, restore, delete).
- Outbound delivery: new queue entries wake the worker immediately via `Notify()`; remote delivery groups recipients by domain, sorts MX records by priority and fails over across MX hosts with dial timeouts.
- Redesigned frontend: no build step, embedded `static/` assets, light/dark theme toggle, SVG icon set, Toast notifications and modal dialogs instead of `alert()`/`confirm()`, drag-and-drop attachments, remote-image privacy toggle for HTML mail, keyboard shortcuts (`C` compose, `/` search, `R` refresh, `J`/`K` next/prev, `Esc` back/close) and a responsive mobile layout.

## Release & deployment workflow

MailGO uses trunk-based development (no permanent `dev` branch): short-lived `feat/*` / `fix/*` branches, GitHub PRs gated by CI (`test` and `build`), Squash Merge into `main`, dual push to GitHub and Gitea (`stoke-2cpu` Actions runner), and immutable `vX.Y.Z` GitHub Releases for production deployment.

The full workflow, branch protection rules, release gates and rollback policy live in `AGENTS.md`.

## Server update & rollback

On the production host (`1panel`), from the deployment directory `/opt/1panel/apps/mailgo/mailgo`:

```bash
# Deploy the latest stable GitHub Release (ignores -rc prereleases)
./update.sh

# Deploy a specific immutable release tag
./update.sh v0.0.1

# Roll back to a previously deployed version (or pre-tags snapshot)
./update.sh pre-tags

# Show current active release and downloaded local versions
./update.sh status

# Run post-deploy health / port / log smoke checks (read-only)
./smoke-check.sh
```

`update.sh` downloads the binary and `checksums.txt` from the GitHub Release, verifies SHA-256, caches versions under `releases/<tag>/`, atomically replaces `mail-server-linux-amd64`, rebuilds the Compose service, waits for `/healthz`, and records the active tag in `current-release`. Set `MAILGO_AUTO_ROLLBACK=1` only when you also want automatic rollback to the previous release if health checks fail.
