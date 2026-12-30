# MailGO

English (canonical) | [中文部署指南](docs/zh-CN/deployment.md) | [Deployment guide](docs/deployment.md)

MailGO is a compact self-hosted mail server written in Go: SMTP inbound and authenticated submission, IMAP4rev1, DKIM signing, SPF/DKIM/DMARC verification, a PostgreSQL-backed outbound queue, scheduled Maildir backups, and an embedded Webmail + admin console with no Node build step.

- Latest tagged release: [GitHub Releases](https://github.com/z1HwanG/MailGo/releases/latest) · [All releases](https://github.com/z1HwanG/MailGo/releases)
- Version state: the behavior below reflects the current `main` branch and the `v0.0.11` feature set. Immutable tagged releases may not include later `main` changes.
- Release history: [CHANGELOG.md](CHANGELOG.md)
- Contributing: [CONTRIBUTING.md](CONTRIBUTING.md) · Security: [SECURITY.md](SECURITY.md)

## Supported and unsupported capabilities

MailGO is designed for a single self-hosted Linux deployment backed by PostgreSQL 17 and local
Maildir storage. See [docs/deployment.md](docs/deployment.md) for operator workflows and
[docs/zh-CN/deployment.md](docs/zh-CN/deployment.md) for the Chinese beginner supplement.

| Area | Supported | Not built in / limits |
|---|---|---|
| SMTP :25 / :587 | Local-only inbound on 25 with SPF/DKIM/DMARC checks (no open relay); STARTTLS + AUTH PLAIN submission on 587 with sender match, local/remote recipients, Sent copy and hourly send limit | Plaintext AUTH, OAuth2/XOAUTH2; inbound port 25 never relays remote recipients; no automatic remote DSNs |
| IMAP | IMAP4rev1 on :143 (STARTTLS) and implicit TLS on :993; LOGIN/AUTH PLAIN, SELECT/LIST/STATUS/APPEND/FETCH/STORE/SEARCH/EXPUNGE/COPY/MOVE/IDLE/UIDPLUS | IMAP `RENAME` is not supported; SASL mechanisms other than PLAIN; POP3 is not provided |
| Webmail/admin HTTP | Embedded Webmail/admin API on plain HTTP `HTTP_ADDR`, cookie sessions and CSRF protection, `GET /healthz` | No native HTTPS listener on `HTTP_ADDR`; terminate TLS at a reverse proxy; no public unauthenticated metrics |
| Accounts/domains | Admin-managed users/domains, optional invite/approval/cap/rate-limited registration, per-domain DKIM generation, DNS guidance and live DNS checks | Automatic registrar/DNS record creation |
| Delivery queue | PostgreSQL-persistent outbound queue, direct MX STARTTLS or relay STARTTLS+PLAIN, retries/backoff, manual retry/delete | Built-in active-active clustering; `REDIS_URL` is read but currently unused (no Redis cache/coordination) |
| Failure notifications | At most one local `multipart/report` DSN to the local envelope sender's INBOX | Remote DSN sending/forwarding; backfill of historical jobs |
| Backups/restore | Scheduled/manual archives, optional encrypted `.zip.enc`, verify/stage/restore with reindexing, offsite upload command hook, offline config extraction/bare-metal recovery | Native S3 client (use `BACKUP_UPLOAD_COMMAND`); queue/spool and external TLS/DKIM key files or upload hook are not archived |
| Monitoring/platform | Admin-protected Prometheus `/metrics` for queue/disk/loaded leaf cert/backup+upload states; optional cooldown-limited alerts via enabled notify channels. Linux amd64/arm64 (`statfs`) and Windows (`GetDiskFreeSpaceExW`) disk collection | No built-in Prometheus/Grafana/panel or email-specific notification channel; alert cooldown is in-memory per process; disk metrics explicitly fail on other platforms; no exhaustive external client certification |

## Production readiness

Before exposing MailGO to real mail traffic, follow the [production readiness checklist](docs/deployment.md#production-readiness-checklist):
configure public DNS (MX/SPF/DKIM/DMARC/PTR), firewall/port 25 routing, a matching trusted TLS
certificate (restart the process after renewal), persistent PostgreSQL 17 with TLS/private
network and backups, mounted persistent Maildir/backup/spool volumes, mode-`0600` `.env` with a
fresh strong `ADMIN_TOKEN` (remove bootstrap credentials after first login), restricted
`ADMIN_ALLOW_IPS`/exact `TRUSTED_PROXY_CIDRS` behind an HTTPS reverse proxy, `BACKUP_ENCRYPTION_KEY`
kept offline with verified restore/offsite drills, and monitoring/alerts tested without leaking
secrets. Automated CI validates real SMTP/IMAP/Webmail behavior only on CI loopback with a
temporary CA and `.example` users; real Internet DNS, public CA issuance, outbound port 25,
third-party clients and external notification providers must be verified on your own host.

## Architecture

- **Go single static binary** (`CGO_ENABLED=0`, `pgx` pure-Go driver). `cmd/server` starts SMTP, IMAP, the backup scheduler, the outbound worker and one HTTP server (`internal/webapi`) that serves both the API and the embedded UI.
- **Maildir on disk** holds message bodies and attachments; directories and Maildir filename flags (`:2,S` on Linux) carry folder and flag state. SMTP DATA, IMAP FETCH, attachment downloads, and backup/restore stream message content; bounded Webmail and inbound-authentication paths may buffer message content in memory.
- **PostgreSQL** is authoritative for accounts, domains, message index metadata, settings and the persistent outbound queue. The connection pool is capped at 8.
- **Redis**: `REDIS_URL` is read into configuration, but MailGO currently has no Redis-backed cache or coordination, so setting it does not change runtime behavior.
- **Outbound queue** persists spool files on disk and retries with exponential backoff. Up to 4 deliveries run concurrently, with at most 2 concurrent connections per destination domain or relay key. Delivery goes directly to priority-ordered MX hosts with failover, or through `RELAY_HOST` with STARTTLS and PLAIN auth.

## Features

### Webmail and workspace

- **Embedded UI**: a single static web UI at `http://host:8080/` (`internal/webapi/static/`, no Node build step) with light/dark themes, a responsive mobile layout, modal dialogs, toasts fixed at the bottom-right (mobile safe-area aware) and keyboard shortcuts (`C` compose, `/` search, `R` refresh, `J`/`K` next/previous, `Esc` back/close).
- **Version display and motion**: the running MailGO version is injected at build time, exposed at `GET /api/version`, and shown in the login footer and sidebar; tagged releases show their tag (for example `v0.0.11`) unchanged and development builds show `dev` / `dev-<sha>` without a misleading `v` prefix. Interaction transitions use shared 120/180/240 ms ease-out/ease-in-out tokens and continuous loading loops derive their period from the shared slow token; the UI honors `prefers-reduced-motion: reduce`, which disables animations and collapses transition durations, while the mailbox usage number/bar and overview KPIs still update changed values immediately with tabular numerals.
- **Login and sessions**: cookie session login (`/api/login`) backed by Argon2id user records; state-changing `/api/*` requests require the `X-Requested-With: XMLHttpRequest` header (CSRF protection). The login page keeps only the MailGO brand mark; login and registration cards share one height and scroll naturally on short screens.
- **Workspace switch**: admins get a "Mailbox / Admin" segmented switch with icons below the MailGO brand row; non-admins stay in the mailbox workspace. Only the mailbox workspace shows the mailbox selector and storage card.
- **Mailbox selector**: a custom lightweight dropdown at the bottom of the sidebar above the mailbox storage card (replaces the native `<select>`). It lists your own mailbox and any managed mailboxes with initial avatars, a "Mine" badge, current check mark, keyboard arrow/`Esc`/outside-click handling and a "Managed" badge with one-click return to your own mailbox. Switching aborts in-flight list requests and clears selection, detail and search results.
- **Admin console layout**: the six tabs (Overview, Users & Registration, Domains & DNS, Delivery Queue, Notifications, Backup & Restore) move into the left sidebar on desktop; on mobile the same tabs scroll horizontally inside the admin page and are reachable from the sidebar drawer. The same DOM is relocated between layouts, so fast tab switches or actions cannot render the wrong page; admin pages show loading progress and retry on failure, and non-notification/backup tables become labelled cards on small screens. Mailbox storage and account cards sit at the bottom-left on both workspaces; the storage bar names the managed mailbox when switching mailboxes and the avatar color follows the login account. The admin overview labels stored configuration values and PostgreSQL database statistics — they are not live SMTP/IMAP probes; the DNS "Check DNS" action reports the current run's timestamp and scope and does not imply stored history.
- **Mail list**: folder navigation (INBOX/Sent/Drafts/Trash plus custom folders), pagination, unread/starred quick views, folder unread/total badges, keyword search over subject and sender with plain-text previews, and disk-to-PostgreSQL reconciliation (`syncMaildir` registers unindexed Maildir files so restored or dropped-in mail appears). Opening a matching draft from Drafts search results opens the draft editor; clearing search preserves the existing list behavior. Star and read/unread actions update the list and counters in place without a full reload; removing a star under the starred filter removes the row and updates paging. Newly generated message-list summaries strip a confident leading raw-message header block — a leading run of at least two standard header fields (for example `From`, `To`, `Subject`, `Date`, `Message-ID`) clearly separated from a non-empty body by a blank line; ambiguous or header-only text is preserved unchanged. This stripping applies only to summaries generated at parse/cache time, so previously cached previews are not re-derived or migrated. Context menus are available for messages, multi-selection, folders and admin tables.
- **Reading**: sandboxed HTML view with a plain-text switch. Scripts, forms, frames, event handlers and remote resources are blocked; safe embedded `<style>` blocks are kept (with `@import`, `url()`, `expression()` and `javascript:` stripped) and remote images load only after explicit confirmation. Plain-text-only mail and mail with an empty HTML part render as formatted text, and the body area adapts to the remaining height. The `Authentication-Results` verdict is shown in the detail view.
- **Attachments**: compose supports multiple attachments via multipart upload (16 MiB total per message); received attachments are listed with full size (read from the parsed summary without decoding attachment bodies) and downloaded as a streamed complete file, aborting the record on error instead of truncating at 64 MiB.
- **Composing**: rich-text (`multipart/alternative` HTML + plain text) with a formatting toolbar, Cc and Bcc (Bcc is stripped from delivered mail and kept only in the sender's Sent copy), Reply / Reply-all / Forward with quoted headers and `In-Reply-To`, and inline quick reply. Reply-all populates Cc from the original recipients while excluding the current account and deduplicating addresses. Recipient parsing preserves commas inside quoted display names and rejects unparseable values. Drafts save manually or automatically every 45 s and reopen from `Drafts` with their attachments intact; removing an attachment marks the draft dirty, and forwarding includes the original attachments or reports a loading error. Deleting moves mail to `Trash` first; a second delete or deleting from `Trash` removes it permanently.
- **Quota enforcement for Webmail local delivery**: `POST /api/send` enforces each local Inbox recipient's configured `quota_bytes` against current usage, pending queue reservations, and the actual MIME size. Delivery is accepted when the total is at or below the quota and rejected with HTTP 507 before enqueue when it exceeds it; a self-send reserves both the Inbox and Sent copies. Non-positive legacy quota values remain unlimited. This enforcement covers Webmail local Inbox delivery only; SMTP, IMAP, drafts, folder moves, and the separate Sent copy are not independently quota-enforced.

### Accounts, registration and admin console

- **User management** (Users & Registration): create users (normal/admin), reset passwords, toggle admin, adjust quota, disable/enable, approve pending accounts and delete with self-protection. Quota updates accept only positive integer values in MiB and reject empty, zero, negative, or overflowing input. Users can change their own passwords and see storage usage/quota. Disabled or pending accounts cannot log in over IMAP or SMTP; revoking admin, resetting a password or changing it invalidates the affected sessions. When managing another mailbox, changing the password changes the login account's password.
- **Admin mailbox switching**: an admin session can switch the active mailbox from the sidebar without logging out, keeps admin console access, and returns to the login account with one click. Mail read or sent after switching acts on the selected mailbox.
- **Registration availability**: self-registration is controlled solely by the per-domain "Allow" switch in Domains & DNS. The login page's registration form asks only for the local part and picks the domain from a dropdown of configured domains showing which are open; when registration is closed the domains are still listed with a notice that eligibility is checked on submit. Users & Registration only groups bulk domain open/close with the restriction settings below.
- **Layered restrictions**: invite code, optional admin approval (`pending` accounts cannot log in until approved), total user cap (`0` = unlimited), reserved local parts (`admin`, `postmaster`, `abuse`, `root`, `hostmaster`, `webmaster`, `security`, `noreply`, `mailer-daemon`, `support`, …), local-part format (3–32 lowercase letters, digits or `. _ -`, starting and ending with a letter/digit, no `..`), password policy (8–128 characters with both letters and digits, not equal to the local part), and in-memory per-IP rate limits (10 registration attempts / 10 minutes, 3 created accounts / hour, 20 failed logins / 10 minutes).
- **Invite code**: one optional active invite code (up to 64 characters). "Uses per code" sets how many registrations the code allows (`0` = unlimited, range 0–100000). "Generate" creates a 12-character code and immediately saves it, replacing the active code; the new code is guaranteed to differ from the current one, and generation plus reset run inside a transaction with conflict checking, so an old code's used count is never reset by mistake. The used counter accumulates successful registrations for the active code even when the code is unlimited (the UI shows "N used; unlimited"; with a limit it shows used / limit and remaining). Saving settings with the same code keeps its counter; changing or clearing the code resets it. Registration consumes one use only after the account insert succeeds, all in one transaction.
- **Domains & DNS**: add/delete domains, toggle per-domain registration, generate or rotate a 2048-bit RSA DKIM key per domain (stored in PostgreSQL and used automatically for that sender's domain, `relaxed/relaxed`, RSA-SHA256), and copy MX/SPF/DKIM/DMARC records. Domain deletion, recreation, and key rotation invalidate cached signers so signing configuration and DNS guidance update immediately. "Check DNS" performs live MX, A/AAAA, SPF, DKIM and DMARC lookups and reports pass / warning / failure with expected versus actual values.

### SMTP, IMAP and delivery

- **SMTP `:25` inbound**: local recipients only — never an open relay. Inbound messages are checked with SPF, DKIM (RSA-SHA256) and DMARC alignment; an `Authentication-Results` header is prepended before local delivery. DMARC failures are annotated, not rejected, so operators can tune DNS first.
- **SMTP `:587` submission**: AUTH PLAIN is required and only offered over TLS (set `TLS_CERT_PATH`/`TLS_KEY_PATH` to enable STARTTLS). The envelope sender must match the authenticated account. Local and remote recipients are accepted, and a copy is saved to the sender's `Sent` folder.
- **Recipient and transaction handling**: display-name recipients are normalized to bare addresses and duplicates are removed for both local delivery and queueing. Messages stream to spool files; local Maildir deliveries and outbound queue rows are committed in one PostgreSQL transaction after files are written, and files are cleaned up if the commit fails. Recipient lookup or local storage failures return temporary `451`. Limits: 50 recipients per transaction and 26,214,400 bytes (25 MiB) per SMTP message, inclusive. Messages up to and including 25 MiB are accepted; larger messages, whether declared with `MAIL FROM SIZE`, discovered during DATA, or received through BDAT, are rejected with permanent `552` before delivery. Remaining BDAT chunk bytes are drained before the transaction is reset, so oversized transfers do not stall the client. EHLO advertises `SIZE` without a numeric parameter because the pinned `go-smtp` release's numeric limit cannot preserve the exact boundary; clients should still enforce the documented 25 MiB limit.
- **Outbound queue**: webmail and SMTP submissions enqueue outbound work in PostgreSQL; the worker also delivers local recipients straight into Maildir. Each recipient has an explicit outcome (queued, delivering, waiting retry, delivered, partial, failed, legacy unknown); queue claims use leases so only the current worker can commit a result, results are persisted in a single update before spool cleanup, and idle workers refill immediately after a delivery instead of waiting for the next 15-second poll. Permanent 5xx DATA responses fail the accepted recipients without retrying, while temporary 4xx responses and lost connections remain retryable. Permanent rejections fail only that recipient; temporary failures retry with backoff while retaining the original spool file, so manual "Retry" in Delivery Queue still works after the retry limit. Final partial jobs retain permanent rejection reasons without accumulating temporary errors or duplicating SMTP text. Delivered jobs cannot be retried, and in-flight jobs cannot be retried or deleted. The admin view shows the full original recipient list, live status, retry time and last error.
- **Delivery failure notifications (DSN)**: final `failed` and `partial` queue jobs generate at most one local delivery-status notification per original queue job, delivered only to the local envelope sender's `INBOX` (never sent remotely and never inserted into `outbound_queue`). The notification is `multipart/report; report-type=delivery-status` with a readable part and per-recipient `Final-Recipient`, `Action: failed`, machine-readable `Status` (`5.0.0` for permanent 5xx, `4.4.0` for exhausted temporary failures) and `Diagnostic-Code`, plus the original `Subject` and `Message-ID` when readable from the spool headers. Partial notifications list only the failed recipients and their accumulated structured reasons across attempts; history is persisted in the expand-only `outbound_bounces` table rather than reconstructed from `last_error`. The snapshot is committed in the same lease-protected transaction as the terminal queue result and before spool cleanup, is recovered on worker restart, and gets a one-time persisted 128-bit random bounce identity plus the persisted render hostname/timestamp; Message-ID, MIME boundary, and dedicated Maildir filename (`mailgo-dsn-<identity>.mailgo`) derive from that identity rather than the queue ID, so retries keep identical content across hostname changes and a restored Maildir in a fresh database that reuses queue IDs cannot collide with old DSN files. Maildir delivery writes and fsyncs the full message in `tmp/` and publishes it with an exclusive hard link (no overwrite). On filesystems without hard links it returns a retryable error and leaves the bounce pending rather than copying partially into `new/`; the `file_relpath` is persisted before completion. Normal Webmail `syncMaildir` indexes ordinary mail as before but does not publish dedicated DSN files unless a matching delivery row is committed, so pending, cancelled, or hard-crash unfinished files stay invisible; explicit backup restore reindexing still indexes restored DSN files without depending on queue tables. Backups likewise stream ordinary unindexed mail as before but exclude dedicated DSN filenames (including moved/flags variants) unless their actual owner and exact full relative path have a committed `messages` index row, so unfinished/cancelled/deleted-queue leftovers are not archived while delivered DSNs survive queue deletion or old restores; index-check errors fail the backup explicitly. One retryable per-recipient bounce delivery failure releases with backoff and continues to later pending recipients in the same bounded pass instead of starving other users. Retries verify exact full file content and length (and reuse an exact existing index trace after an explicit reindex or user move/flag-rename); missing, corrupt, partial, or mismatched files are left untouched and suppress only that job so later pending bounces continue, and a missing recorded file is never resurrected. Ambiguous commit results check whether delivery already committed and never delete a possibly committed file; local Maildir/index failures keep the same dedicated file for retry with a short backoff. Known limitation: an unpublished or cancelled DSN file left on disk by a hard crash or lease-expiry cancellation remains an invisible orphan skipped by normal sync until manually cleaned up; deleting the committed message or moving/flag-renaming it does not recreate it. Bounce messages carry `Auto-Submitted: auto-replied`, `X-Auto-Response-Suppress: All`, and `Precedence: bulk`; empty envelope senders, non-local senders, `mailer-daemon`, auto-generated/bulk originals, and originals with `Content-Type: multipart/report; report-type=delivery-status` are suppressed. Manual retries cancel an unclaimed pending bounce as a suppressed tombstone (an active bounce lease rejects retry/delete atomically; after lease expiry retry/delete converge safely with leftover files still hidden from normal sync) and never create a second notification. Historical completed jobs and legacy in-flight jobs that already had unrecoverable permanent-failure history are not backfilled; that legacy flag is derived in the outbound worker from prior `had_permanent_failure` or `partial` state. Original bodies, attachments, and credentials are never included.
- **IMAP4rev1** on `:143` (STARTTLS) and `:993` (implicit TLS once certificates are configured): LOGIN / AUTH PLAIN, SELECT, LIST, STATUS, APPEND, FETCH, STORE, SEARCH, EXPUNGE, COPY, MOVE and IDLE (5-second polling). STORE, COPY, MOVE, UID EXPUNGE, SEARCH, and their UID forms resolve a standalone `*` to the current maximum sequence number or UID. After an APPEND or COPY metadata write fails, MailGO verifies whether the row was actually committed and, when it was not, attempts to purge the new Maildir file. This cleanup is best-effort: verification or purge errors are returned to the client and logged as a possible Maildir orphan, and the operation is not reported as successful. SEARCH evaluates sequence/UID sets and flag criteria only — it is not a full-text search. Folder counts, IDLE polling and sequence/UID range FETCH use database range queries and aggregates instead of loading every message in a folder. UIDs map to PostgreSQL message row IDs, and Maildir filename flags and database flags stay in sync across Web and IMAP.
- **DKIM fallback**: `DKIM_PRIVATE_KEY_PATH` with optional `DKIM_DOMAIN` / `DKIM_SELECTOR` still works when no per-domain key is stored.

### New-mail notifications

- The "Notifications" admin tab renders one card per channel. Six channels are supported: **Bark**, **WeCom**, **DingTalk**, **Feishu**, **Telegram** and **Webhook**.
- Each channel has its own enabled switch, display name and connection fields (Bark URL; WeCom webhook URL; DingTalk webhook URL plus optional sign secret; Feishu webhook URL plus optional sign secret; Telegram bot token and chat ID; generic JSON webhook URL) with a dynamic connection hint.
- Any number of enabled channels push in parallel for each new-mail event. "Save all" saves all channels, channels can be tested individually or all enabled channels at once, and deleting a channel clears only that channel's configuration while keeping the others.
- Settings live in PostgreSQL and apply without a restart. Single-channel configuration saved by older versions (enabled flag, provider, name) is migrated automatically: only the legacy active provider is enabled under the new per-channel keys.
- Notifications fire on new local mail delivery: inbound SMTP and queue local delivery (including webmail-to-local).
- **Sensitive field masking is a UI-only convenience**: in the Webmail Notifications page, channel addresses, secrets and tokens are masked by default with keyboard-accessible show/hide toggles that reset on channel switch, save, or reload. Masking happens only in the browser: the admin API (`GET`/`PUT`/`DELETE /api/admin/notify`) returns and stores the original values, and saves submit the real value, so the server never persists or returns a masked placeholder.

### Operational metrics and alerts

- **`GET /metrics`** serves Prometheus text format (`text/plain; version=0.0.4`). It uses the exact same admin wrapper as admin APIs: an admin session or `Authorization: Bearer <ADMIN_TOKEN>` plus `ADMIN_ALLOW_IPS` and `TRUSTED_PROXY_CIDRS` checks, so forwarded client IPs are trusted only from configured proxies. `GET /healthz` remains unauthenticated and unchanged (`ok`). Example: `curl -H "Authorization: Bearer $ADMIN_TOKEN" http://127.0.0.1:8080/metrics`.
- **Metrics exposed**:
  - `mailgo_outbound_queue_pending` (unfinished jobs), `mailgo_outbound_queue_oldest_wait_seconds` (oldest unfinished `created_at` age in seconds, `0` when none), and `mailgo_outbound_queue_failed` (terminal `outcome='failed'` jobs), computed by PostgreSQL aggregate queries. `mailgo_outbound_queue_metrics_success` is `0` when the query fails and queue gauge values are omitted rather than faked as `0`.
  - `mailgo_disk_free_bytes{dir="data|maildir|backup"}` and `mailgo_disk_free_percent` (available bytes / total filesystem bytes, using the unprivileged-available figure on Linux) plus `mailgo_disk_collection_success{dir=...}`. Free values for an unreadable/missing directory are omitted instead of reported as `0`; Linux uses `statfs` and Windows uses `GetDiskFreeSpaceExW` (other platforms report collection failure cleanly).
  - `mailgo_tls_cert_configured` and `mailgo_tls_cert_not_after_timestamp_seconds` taken from the leaf certificate loaded into memory at process startup (`NotAfter` is omitted when TLS is not configured, distinct from an expired certificate).
  - `mailgo_backup_last_run_state{state=...}` and `mailgo_backup_last_run_trigger{trigger="manual|scheduled|unknown"}` (one-hot `success`/`failed`/`unknown`), `mailgo_backup_last_run_timestamp_seconds`, `mailgo_backup_last_success_known` and `mailgo_backup_last_success_timestamp_seconds` (omitted until a success exists), and `mailgo_backup_upload_state{state="success|failed|timeout|disabled|unknown"}` (strictly one-hot: exactly one label is `1`, with any unknown/corrupt state normalized to `unknown`). Upload timeout is surfaced separately even though existing upload sidecars record its state as `failed` with a timeout error. Local run outcome (`trigger`, state, completion/last-success time) and upload completion are stored separately in the small atomic sidecar `$BACKUP_DIR/.mailgo-backup-status.json` (no error strings/paths, ignored by archive listing/pruning and never included in archives). Local outcome is recorded in gate execution order before releasing the gate, so the last run never moves backwards and a failed local run keeps the previous last-success time and archive. Upload runs outside the gate and updates only the upload summary of its matching latest archive/local-run sequence, so a slow upload A finishing after newer backup B cannot overwrite B's trigger, state, success time, archive, or upload result. Before B's upload finishes its upload state is `unknown` (upload pending); if B fails locally without creating an archive, A's still-matching latest upload may complete and update the upload state while B's local failure/last-success fields remain intact. Cancellation before acquiring the gate (already canceled, or canceled while waiting) leaves status unchanged; once gate acquisition and backup work start, cancellation is recorded as that local run's failed outcome. Status persistence errors never fail or delete a backup archive; `OpsStatus` consults the tracked archive's existing `.upload.json` sidecar when present and falls back to the persisted summary after sidecar/archive deletion (never fabricating `disabled` when a sidecar is missing and `UploadCommand` is empty). Metrics reads never scan Maildir or list all archives; local backup status is collected first with the caller context and the PostgreSQL queue query gets its own independent 5-second child budget, so a queue timeout still leaves backup and disk metrics/alert states available. Before the first recorded run (or on pre-upgrade installs until a run completes), run/upload states are `unknown`.
  - `mailgo_alert_state{check="queue|disk|certificate|backup|backup_upload",state="normal|firing|disabled|unknown"}` (one state series set per check with value `1`) and the configured threshold values. `disabled` means alerts are off or that check's threshold/check is disabled (or TLS is not configured for the certificate check); `unknown` means input collection failed or backup state has never been recorded; `unknown` neither fires an alert nor treats an existing alert episode as recovered.
- **Optional operational alerts**: disabled by default (`OPS_ALERTS_ENABLED=false`); when enabled they are evaluated once at startup and every minute through the existing enabled notification channels (never to mailboxes or external email addresses). Delivery requires **at least one enabled channel to actually succeed**: partial success counts as delivered (logged only with a fixed redacted failure line without endpoint/body/provider text); all-failed or no-enabled-channel attempts do not commit cooldown/`notified` and are retried on the next evaluation. Each condition category (`queue`, `disk`, `certificate`, `backup`, `backup_upload`) sends at most one firing alert per `OPS_ALERT_COOLDOWN` (default `1h`) and retries a failed recovery notification until it succeeds, then never repeats it; an alert never delivered to any channel never triggers a false recovery. Messages contain only fixed category text and numeric values/states—never usernames, credentials, absolute paths, raw errors, or webhook URLs. Notification HTTP work runs on a dedicated background loop with bounded timeouts, outside the request path, backup lock, and delivery workers.
  - Queue (combined `queue` category): pending count `>= OPS_ALERT_QUEUE_PENDING` (default `100`) or oldest wait `>= OPS_ALERT_QUEUE_OLDEST` (default `30m`); setting either threshold `<=0` disables that sub-condition, and setting both `<=0` disables the category.
  - Disk (`disk`): free percent `<= OPS_ALERT_DISK_FREE_PERCENT` in any monitored directory (default `10`, i.e. `<=10%` fires and `>10%` is normal); `<=0` disables the category.
  - Certificate (`certificate`): loaded process leaf `NotAfter` within `OPS_ALERT_CERT_DAYS` days (default `14`, exact boundary fires; expired also fires); `<=0` or no loaded TLS certificate disables this category.
  - Backup run and upload (`backup`, `backup_upload`): enabled by `OPS_ALERT_BACKUP_FAILURE=true` by default when master alerts are enabled. The latest failed local backup fires `backup`; latest upload state `failed` or `timeout` fires `backup_upload`. Upload `disabled` or `success` is normal for upload-failure alerting.
- Non-secret `OPS_ALERT*` environment values are included in the reference-only backup recovery snapshot whitelist; `OPS_ALERTS_ENABLED` must still be intentionally enabled after recovery.

### Data, cache and migrations

- **Migrations**: forward-only DDL embedded in the binary (`001_init.sql` … `008_outbound_bounces.sql`) runs at startup. `005_message_cache_stats.sql` is idempotent and expand-only: it records itself in `schema_migrations`, adds `summary`, `has_attachment`, `summary_cached_at` and `header_cached_at` to `messages` plus `used_bytes` and `message_count` to `users` (all with defaults), creates indexes, trigger functions and triggers, and performs a one-time backfill of user usage/message totals and cached headers for existing mail. Newer expand-only migrations (`006`–`008`) add mailbox UID tracking, authentication audit/rate-limit tables, and `outbound_bounces` snapshots for delivery failure notifications without altering existing queue columns. An older binary can still run against the new schema and simply ignores the new tables, columns and triggers.
- **Message cache and stats**: list previews, attachment badges, user quota and message counts are maintained by database cache columns and triggers; the list API lazily backfills the summary cache for old messages and avoids re-parsing bodies. Invalidating a message clears its cached summary so stale previews are not shown.
- **Search**: wildcards in search terms are escaped and internal paths no longer match. At startup the migration tries to enable the optional `pg_trgm` extension and create GIN trigram indexes on `messages.subject` and `messages.sender`; if the extension is unavailable or the database user lacks permission, MailGO keeps the plain SQL `ILIKE` query as a fallback.

### Backups and restore

- **Archive scope**: each archive contains `maildir/` (live Maildir files; `tmp/` and transient restore staging are skipped; dedicated DSN files need a committed index row for their owner and exact path, and index-check errors fail the backup instead of silently including or dropping them), `database/core.json` (users including `quota_bytes` and password hashes, domains including per-domain DKIM private keys, settings, and mailboxes — no `pg_dump` dependency), an optional streaming `database/message-flags.jsonl` for persisted message flags, `config/runtime.json` (whitelisted runtime configuration snapshot), and `manifest.json` with SHA-256 hashes for every entry. Message index columns are rebuilt after restore. Older backups without `mailboxes`, `message-flags.jsonl`, or `config/runtime.json` remain restorable; quota values already present in their `core.json` are applied. Backups also contain credentials and DKIM private keys, so protect them accordingly.
- **Archive boundaries**: external files are not copied into the archive — TLS certificates/keys, the fallback DKIM private key file (`DKIM_PRIVATE_KEY_PATH`), `.env`, and the upload hook executable must be backed up separately; only their configured paths appear in `config/runtime.json`. The outbound queue/spool (`outbound_queue` and `$DATA_DIR/spool`) is not archived, so pending outbound messages are not migrated by backup/restore; local Maildir messages and the archived database rows are restored.
- **Encryption**: set `BACKUP_ENCRYPTION_KEY` (at least 16 bytes) to encrypt new backups, or leave it empty for legacy plaintext `.zip` archives. Encrypted archives use `AES-256-GCM` with a per-archive key derived through `PBKDF2-HMAC-SHA256` and a random salt (Go standard library), fixed-size authenticated chunks, and an encrypted metadata chunk that stores the exact plaintext length; truncation, appended data, corruption, and wrong or missing keys are rejected with clear errors before any live data changes. Plaintext ZIP output is never written under `BACKUP_DIR`: the ZIP stream is encrypted directly into a temporary file and atomically renamed to `<name>.zip.enc`. Legacy plaintext `.zip` archives remain verifiable, downloadable, and restorable whether or not a key is configured. Downloads and the upload hook receive the stored bytes, so encrypted backups leave MailGO as ciphertext. Keep the key offline and separate from the backups: it is never stored in an archive or configuration snapshot. To rotate, keep the old key available offline for old archives, set the new key, and create a new backup; MailGO uses one active key at a time (switch the key temporarily to restore an older archive).
- **Runtime configuration snapshot**: `config/runtime.json` is a strict whitelist of MailGO environment settings. Non-secret settings are always included; secret settings (`DATABASE_URL`, `REDIS_URL`, `ADMIN_TOKEN`, `RELAY_PASSWORD`, `BOOTSTRAP_ADMIN_PASSWORD`) are included only when the archive is encrypted. `BACKUP_ENCRYPTION_KEY`, test variables, and unlisted environment variables are never included. The snapshot is reference-only for recovery and is never applied automatically or allowed to overwrite the live runtime configuration; restore reads only core rows, Maildir files, and message flags. Admin backup listings and creation responses include `encrypted` and an `upload` status object; download endpoints keep `.zip.enc` bytes unchanged and serve them as `application/octet-stream`.
- **Serialization**: manual and scheduled backups and full restores share one cancellable gate, so a restore (database restore, Maildir commit, folder creation and reindexing) never overlaps a backup; archive filenames are allocated uniquely so concurrent or repeated runs never overwrite an existing archive.
- **Schedule**: stored in PostgreSQL and editable from both Overview and Backup & Restore with the same compact controls (both pages read the latest persisted values and block duplicate submits). **Auto-backup interval** accepts seconds, minutes, hours or days — `0` disables automatic backups. **Retention count** is how many newest completed archives to keep — `0` keeps the full history. Inputs are validated as non-negative integers (interval up to 10 years, retention 0–100000). Defaults come from `BACKUP_INTERVAL` (`24h`) and `BACKUP_KEEP` (`7`). Saving wakes the scheduler immediately: the next run is recalculated without a restart, and retention pruning runs after each automatic backup.
- **Offsite upload hook**: set `BACKUP_UPLOAD_COMMAND` to an absolute executable path to enable delivery after each successful manual or scheduled backup; leave it empty to disable uploads. The executable is invoked directly (no shell), receives exactly one argument — the absolute path of the finalized archive (the `.zip.enc` ciphertext when encryption is enabled) — runs with a restricted environment whitelist (`PATH`, `HOME`, `USERPROFILE`, `TMPDIR`, `TEMP`, `TMP`, `LANG`, `LC_ALL`, `TZ`, `SystemRoot`, `WINDIR`; never `ADMIN_TOKEN`, database URLs, or `BACKUP_ENCRYPTION_KEY`), and is bounded by `BACKUP_UPLOAD_TIMEOUT` (`5m` default). Exit code 0 records `success`; a non-zero exit, timeout, or start error records `failed` without deleting or corrupting the local archive. Sanitized status is saved as `<archive>.upload.json` beside the archive (state, sanitized error, exit code, timestamps) for admin listings and future status reporting, and logs contain only the archive name, state, sanitized error, and exit code (never hook output, environment, or secrets).
- **Offline config extraction**: on an empty host before MailGO can start (no `DATABASE_URL` or `ADMIN_TOKEN` required), run the same binary with `backup-extract-config <archive-path> <new-output-path>`. The subcommand is dispatched before `config.Load()`, database connections, or listeners; it reads the key only from `BACKUP_ENCRYPTION_KEY` (never from argv), verifies the entire archive and manifest first, and writes `config/runtime.json` to a newly created exclusive `0600` file (refusing to overwrite, cleaning up on write failure). It never prints snapshot contents to stdout/logs and never applies configuration automatically; missing snapshots (legacy archives), wrong/missing keys, corrupt/truncated archives, and bad arguments fail clearly without starting the server.

#### Bare-metal recovery from an encrypted archive (Linux binary)

1. Install the matching `mail-server-linux-amd64` or `mail-server-linux-arm64` binary for the new host architecture and PostgreSQL on the new host. Create the directory layout (`/data/maildir`, `/data/backups`, `/data/spool`) and copy the encrypted archive into `BACKUP_DIR`. Copy the separately backed-up external files to their configured paths: TLS certificate/key (`TLS_CERT_PATH`/`TLS_KEY_PATH`), fallback DKIM private key (`DKIM_PRIVATE_KEY_PATH`), and the upload hook executable. Do not reuse the old `.env`; recreate it in step 3. Per-domain DKIM private keys are already inside the archive's `database/core.json`.
2. Extract the runtime snapshot offline with the archive key loaded from offline storage (the key is not in the archive and must never be passed as a command-line argument):
   ```bash
   read -rsp 'BACKUP_ENCRYPTION_KEY: ' BACKUP_ENCRYPTION_KEY; echo
   export BACKUP_ENCRYPTION_KEY
   # Use the binary matching the host architecture (amd64 or arm64).
   ./mail-server-linux-amd64 backup-extract-config \
     /data/backups/backup-YYYYMMDD-HHMMSS-xxxxxxxx.zip.enc \
     /root/mailgo-runtime.json
   chmod 600 /root/mailgo-runtime.json
   ```
   The command verifies the full archive and manifest, refuses to overwrite an existing output file, and prints only the destination path (never snapshot contents or the key). A plaintext `.zip` archive created with encryption disabled does include a snapshot and extracts successfully without a key. Pre-snapshot legacy archives have no `config/runtime.json` and fail extraction clearly; restore those through the server's normal restore flow instead.
3. Recreate `/opt/mailgo/.env` manually from `/root/mailgo-runtime.json` (the snapshot is never applied automatically). Set a fresh `DATABASE_URL` for the new PostgreSQL database and a fresh `ADMIN_TOKEN`; create the database user interactively so the new database password does not enter shell history or process arguments:
   ```bash
   sudo -u postgres createuser --pwprompt mailgo
   sudo -u postgres createdb -O mailgo mailgo
   ```
   Populate the whitelisted non-secret values from the snapshot, add `BACKUP_ENCRYPTION_KEY` from offline storage, and point `TLS_CERT_PATH`, `TLS_KEY_PATH`, and `DKIM_PRIVATE_KEY_PATH` at the separately copied files. For the initial recovery start, set `BACKUP_INTERVAL=0` and leave `BACKUP_UPLOAD_COMMAND` empty (and optionally `BACKUP_KEEP=0`) so the scheduler cannot create an empty backup, upload it, or prune the archive you are about to restore before `/restore` runs; configure the normal schedule and upload hook after recovery completes. Do not carry `BOOTSTRAP_ADMIN_EMAIL`/`BOOTSTRAP_ADMIN_PASSWORD` from the old snapshot into the new `.env`: leave them unset so the fresh database stays empty until restore, otherwise a stale bootstrap administrator could remain after restore. If a temporary bootstrap account is unavoidable, use a brand-new unique password and delete or rotate that account immediately after restore. Do not print secrets to shell history or logs, and delete `/root/mailgo-runtime.json` after copying values into the protected `.env`.
4. Start the server (for example as a standalone binary on its default HTTP port `:8080`, via systemd, or via the existing Compose layout — note the bundled Compose mapping uses host port `18080`, so adjust the URLs below if you use it) so migrations run and the HTTP admin API listens; restore does not overwrite the environment you just created. If the snapshot contains `ADMIN_ALLOW_IPS`, ensure the address you restore from is allowed (or leave `ADMIN_ALLOW_IPS` empty for the local restore and reapply it afterwards). In a second shell load the same `.env` and verify/restore the archive without placing the admin token in process arguments:
   ```bash
   set -a; . /opt/mailgo/.env; set +a
   umask 077
   printf 'header = "Authorization: Bearer %s"\n' "$ADMIN_TOKEN" > /root/mailgo-curl.conf
   ARCHIVE=backup-YYYYMMDD-HHMMSS-xxxxxxxx.zip.enc
   curl -fsS --config /root/mailgo-curl.conf -X POST \
     "http://127.0.0.1:8080/api/admin/backups/${ARCHIVE}/verify"
   curl -fsS --config /root/mailgo-curl.conf -X POST \
     "http://127.0.0.1:8080/api/admin/backups/${ARCHIVE}/restore"
   rm -f /root/mailgo-curl.conf
   ```
   The new `ADMIN_TOKEN` authorizes the restore; restored user/admin accounts and their password hashes come from the archive, so log in with the restored account credentials (or change credentials via the admin API after restore if new ones are required).
5. Verify recovery boundaries: log in to Webmail with a restored account and read an old message from `INBOX`; confirm users, domains, settings, mailboxes, and the backup schedule; verify the restored per-domain DKIM key by checking the admin DNS guide/signing a new outbound message with the original selector and matching DNS TXT record. External TLS/fallback DKIM files and the upload hook executable are not archived and must be present at the configured paths; pending outbound queue/spool messages are not restored. Run a fresh encrypted backup and verify it before retiring the old host.
- **Restore safety**: only one restore runs at a time. Before changing anything, the archive is verified against its manifest in both directions (missing or unlisted entries, duplicate entries, corrupt entries and unsafe paths are rejected; SHA-256 is checked; encrypted archives are verified through the configured key and reject missing or wrong keys, corruption, and truncation). Maildir files are staged, users/domains/settings/mailboxes are restored in one database transaction (existing `uidvalidity` values and `last_uid` are never overwritten), the staged files are swapped in, backed-up empty folders are created, and only the files actually restored are reindexed (title, sender, size and folder recomputed, backed-up flags merged with Maildir filename flags, stale cached summaries cleared) with restored / indexed / failed counts reported. Backups created before `message-flags.jsonl` existed can only recover flags present in Maildir filenames (`\Seen`, `\Flagged`, plus standard `R`/`T`/`D` letters such as `\Answered` if already on disk), so DB-only `\Answered` flags from those older archives cannot be recovered. Restored settings may change the backup schedule; the scheduler is woken after the restore settles.

## Configuration

Runtime configuration is read from environment variables (`internal/config/config.go`):

| Variable | Default | Purpose |
|---|---|---|
| `DATABASE_URL` | — (required) | PostgreSQL connection string |
| `ADMIN_TOKEN` | — (required) | Bearer token for non-browser admin API clients; comma-separated values allow zero-downtime token rotation |
| `ADMIN_ALLOW_IPS` | empty | Optional comma-separated IPs/CIDRs allowed to call `/api/admin/*`; empty allows any client that passes authentication |
| `TRUSTED_PROXY_CIDRS` | empty | Optional comma-separated IPs/CIDRs of trusted reverse proxies for Webmail client-IP derivation; empty keeps the direct TCP peer and ignores forwarded headers |
| `MAIL_HOSTNAME` | `mail.localhost` | SMTP greeting hostname |
| `DATA_DIR` | `/data` | Data root; the spool directory is `$DATA_DIR/spool` |
| `MAILDIR_ROOT` | `/data/maildir` | Maildir root |
| `BACKUP_DIR` | `/data/backups` | Backup archive directory |
| `REDIS_URL` | empty | Read into configuration; currently no Redis-backed cache or coordination |
| `HTTP_ADDR` | `:8080` | HTTP API + Web UI listen address |
| `SMTP_ADDR` | `:25` | Inbound SMTP |
| `SUBMISSION_ADDR` | `:587` | Authenticated submission |
| `IMAP_ADDR` | `:143` | IMAP with STARTTLS |
| `IMAPS_ADDR` | `:993` | IMAP over TLS |
| `TLS_CERT_PATH`, `TLS_KEY_PATH` | empty | Certificate and key enabling STARTTLS on SMTP/IMAP and TLS on port 993 |
| `DKIM_PRIVATE_KEY_PATH` | empty | Fallback DKIM private key |
| `DKIM_DOMAIN`, `DKIM_SELECTOR` | empty, `default` | Fallback DKIM domain and selector |
| `RELAY_HOST`, `RELAY_PORT` | empty, `587` | Optional smarthost |
| `RELAY_USERNAME`, `RELAY_PASSWORD` | empty | Smarthost PLAIN credentials |
| `BACKUP_INTERVAL` | `24h` | Default auto-backup interval (`0` disables); the admin setting overrides it once saved |
| `BACKUP_KEEP` | `7` | Default retention count (`0` keeps all); the admin setting overrides it once saved |
| `BACKUP_ENCRYPTION_KEY` | empty | Passphrase (minimum 16 bytes) enabling streaming encryption of new backups as `.zip.enc`; empty keeps legacy plaintext `.zip`; never written into archives or configuration snapshots |
| `BACKUP_UPLOAD_COMMAND` | empty | Optional absolute executable path invoked after each successful backup with only the absolute archive path (ciphertext when encrypted); empty disables offsite upload |
| `BACKUP_UPLOAD_TIMEOUT` | `5m` | Positive timeout for the offsite upload hook; timeouts are recorded as failed without deleting the local archive |
| `OPS_ALERTS_ENABLED` | `false` | Opt-in periodic operational alerts through already-enabled notification channels (`true`/`false`) |
| `OPS_ALERT_QUEUE_PENDING` | `100` | Pending queue alert threshold (`>=`); `<=0` disables this sub-condition |
| `OPS_ALERT_QUEUE_OLDEST` | `30m` | Oldest unfinished job age alert duration (`>=`); `<=0` disables this sub-condition |
| `OPS_ALERT_DISK_FREE_PERCENT` | `10` | Minimum disk free percent before alert (`<=`); `<=0` disables (`>100` is invalid) |
| `OPS_ALERT_CERT_DAYS` | `14` | Loaded TLS leaf expiry warning window in days (`<=`); `<=0` disables |
| `OPS_ALERT_BACKUP_FAILURE` | `true` | Boolean (`true`/`false`, not a numeric disable switch): enable local backup failure and upload failure/timeout alerts when `OPS_ALERTS_ENABLED=true` |
| `OPS_ALERT_COOLDOWN` | `1h` | Must be a strictly positive duration (`0s`, negative, or malformed values are rejected as invalid config); minimum repeat-alert interval per firing category, with one recovery message per notified episode |
| `SEND_LIMIT_PER_HOUR` | `100` | Per-account hourly outbound send limit enforced on Webmail send and SMTP submission (`0` disables) |
| `BOOTSTRAP_ADMIN_EMAIL`, `BOOTSTRAP_ADMIN_PASSWORD` | empty | One-time initialization of the admin account and INBOX on a brand-new empty user database (same transaction); skipped when users already exist or after initialization, including disabled, demoted or deleted admins. An empty database with these variables unset is not marked initialized |

Authentication failures from Webmail login, authenticated SMTP submission (587), and IMAP are recorded in PostgreSQL (`login_attempts`) and throttled per IP and per account across restarts: 20 failures per IP or 10 failures per account within 10 minutes return HTTP 429 on Webmail, SMTP 451 on submission, or an IMAP tagged `NO [UNAVAILABLE]` response. Webmail derives the client address from the direct TCP peer by default. `X-Real-IP` / the last `X-Forwarded-For` entry are honored only when that peer matches a CIDR in `TRUSTED_PROXY_CIDRS` (for example a TLS-terminating reverse proxy); with no trusted proxies configured, forwarded headers are ignored. Because the same derived address also feeds per-IP throttling and `ADMIN_ALLOW_IPS`, configure only proxies that overwrite these headers rather than passing client-supplied values through. SMTP and IMAP always use the TCP peer address rather than proxy headers. Audit rows older than 30 days and send-limit rows older than 7 days are pruned periodically.

`SEND_LIMIT_PER_HOUR` counts accepted outbound messages per account in a sliding one-hour window inside the same PostgreSQL transaction that enqueues or commits the message, so quota failures, local-delivery rollback, and failed transactions do not consume quota. Webmail and authenticated SMTP submission share the same counter and per-account serialization; over-limit requests return HTTP 429 or SMTP 452, are logged, and are sent to configured notification channels as a security alert (`event=send_rate_limit`). Setting `SEND_LIMIT_PER_HOUR=0` disables enforcement.

## API quick reference

`cmd/server` exposes the Web UI, session API and admin API through the single `webapi` handler on `HTTP_ADDR`; there is no separate admin listener. `GET /healthz` returns `ok`. `GET /metrics` serves Prometheus metrics protected by the admin wrapper (Bearer admin token or admin session plus `ADMIN_ALLOW_IPS`/`TRUSTED_PROXY_CIDRS`).

Authentication:

- **Browser / session**: log in at `/` (cookie `session`). State-changing `/api/*` requests must send `X-Requested-With: XMLHttpRequest` for CSRF protection.
- **Non-browser clients**: send `Authorization: Bearer $ADMIN_TOKEN`. The token bypasses the CSRF header requirement and grants admin access to `/api/admin/*`. On user-scoped `/api/*` routes (messages, folders, send, drafts) the token acts on the mailbox named by `X-User-Email`.

```bash
# Health
curl http://127.0.0.1:8080/healthz

# Create a user (admin)
curl -X POST -H "Authorization: Bearer $ADMIN_TOKEN" -H "Content-Type: application/json" \
  -d '{"email":"alice@example.com","password":"secret123","is_admin":false}' \
  http://127.0.0.1:8080/api/admin/users

# Send through Webmail; local Inbox delivery is checked against the actual MIME size
curl -X POST -H "Authorization: Bearer $ADMIN_TOKEN" -H "X-User-Email: alice@example.com" \
  -H "Content-Type: application/json" \
  -d '{"to":["bob@example.com"],"subject":"Quota check","text":"Hello"}' \
  http://127.0.0.1:8080/api/send

# Trigger, list and verify backups (BACKUP_NAME is the archive name returned by the list endpoint)
BACKUP_NAME="backup-20261227-000000-1a2b3c4d.zip"
curl -X POST -H "Authorization: Bearer $ADMIN_TOKEN" http://127.0.0.1:8080/api/admin/backups
curl -H "Authorization: Bearer $ADMIN_TOKEN" http://127.0.0.1:8080/api/admin/backups
curl -X POST -H "Authorization: Bearer $ADMIN_TOKEN" \
  "http://127.0.0.1:8080/api/admin/backups/${BACKUP_NAME}/verify"

# Read or change the backup schedule (interval in seconds; 0 disables, keep 0 keeps all)
curl -H "Authorization: Bearer $ADMIN_TOKEN" http://127.0.0.1:8080/api/admin/backup-settings
curl -X PUT -H "Authorization: Bearer $ADMIN_TOKEN" -H "Content-Type: application/json" \
  -d '{"interval_seconds":86400,"keep":7}' http://127.0.0.1:8080/api/admin/backup-settings

# Registration limits and invite code
curl -X PUT -H "Authorization: Bearer $ADMIN_TOKEN" -H "Content-Type: application/json" \
  -d '{"invite_code":"WELCOME2026","invite_limit":10,"approval_required":true,"max_users":100}' \
  http://127.0.0.1:8080/api/admin/registration
curl -X POST -H "Authorization: Bearer $ADMIN_TOKEN" -H "Content-Type: application/json" \
  -d '{"uses":20}' http://127.0.0.1:8080/api/admin/registration/invite

# Notification channels: list, save multiple channels, test all enabled (or one via {"channel":{...}})
curl -H "Authorization: Bearer $ADMIN_TOKEN" http://127.0.0.1:8080/api/admin/notify
curl -X PUT -H "Authorization: Bearer $ADMIN_TOKEN" -H "Content-Type: application/json" \
  -d '{"channels":[{"provider":"bark","enabled":true,"name":"Bark","bark_url":"https://api.day.app/KEY"},{"provider":"wecom","enabled":true,"name":"WeCom","wecom_url":"https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=KEY"}]}' \
  http://127.0.0.1:8080/api/admin/notify
curl -X POST -H "Authorization: Bearer $ADMIN_TOKEN" http://127.0.0.1:8080/api/admin/notify/test
```

`POST /api/send` returns HTTP `507` with a JSON error when a local Inbox recipient would exceed quota. The message is rejected before enqueue and the source draft is kept. This enforcement applies only to Webmail local Inbox delivery; SMTP, IMAP, drafts, folder moves, and the separate Sent copy are not independently quota-enforced. `PATCH /api/admin/users/{email}` accepts `quota_mb` only as a positive integer number of MiB and returns HTTP `400` for empty, zero, negative, or overflowing values.

Protected metrics route (same admin auth and IP/proxy rules): `GET /metrics`.

Admin routes (Bearer token or admin session): `GET /api/admin/stats`; `GET|POST /api/admin/users`, `PATCH|DELETE /api/admin/users/{email}`; `GET|POST /api/admin/domains`, `PATCH|DELETE /api/admin/domains/{domain}`, `POST /api/admin/domains/{domain}/dkim`; `GET /api/admin/dns`, `GET /api/admin/dns/check`; `GET|PUT /api/admin/registration`, `POST /api/admin/registration/invite`; `GET|PUT|DELETE /api/admin/notify`, `POST /api/admin/notify/test`; `GET /api/admin/queue`, `POST /api/admin/queue/{id}/retry`, `DELETE /api/admin/queue/{id}`; `GET|POST /api/admin/backups`, `GET|PUT /api/admin/backup-settings`, `DELETE /api/admin/backups/{name}`, `POST /api/admin/backups/{name}/verify`, `POST /api/admin/backups/{name}/restore`, `GET /api/admin/backups/{name}/download`.

## Release, deployment and rollback

### Releases and CI

MailGO uses trunk-based development: short-lived topic branches, GitHub PRs gated by CI (`test` and `build`), Squash Merge into `main`, a mirror push to Gitea, and immutable `vX.Y.Z` GitHub Releases. The full contributor workflow and quality gates live in [AGENTS.md](AGENTS.md) and [CONTRIBUTING.md](CONTRIBUTING.md).

- Pushing a `v*` tag runs the release job, which validates the SemVer tag, reads the matching section of [CHANGELOG.md](CHANGELOG.md), and publishes an immutable GitHub Release with `mail-server-linux-amd64`, `mail-server-linux-arm64`, and `checksums.txt`. Existing tags and releases are never recreated or overwritten.
- Pushes to `main` and pull requests run tests and the Linux amd64/arm64 builds and upload a per-commit artifact containing both binaries and `checksums.txt`; they do not publish a release.

### Server update and rollback

See [docs/deployment.md](docs/deployment.md) (English canonical) or [docs/zh-CN/deployment.md](docs/zh-CN/deployment.md) (中文新手补充) for the full `.env.example`-based deployment checklist and production readiness guidance.

`deploy/update.sh` is the versioned deployment and rollback script for a Docker Compose deployment (`deploy/docker-compose.yml` builds `deploy/Dockerfile.runtime` from the verified prebuilt release binary at the legacy active filename `mail-server-linux-amd64` — its contents match the host architecture and the script does not compile Go source — reads runtime configuration from `.env`, and mounts the Maildir, backups and spool volumes). Run it from the deployment directory:

Scripts and example commands require Docker Engine with Compose v2 (`docker compose`), `curl`, `python3` (used by `update.sh` GitHub JSON parsing and `smoke-check.sh` socket checks), `openssl` (for `ADMIN_TOKEN`/`BACKUP_ENCRYPTION_KEY` and certificate generation examples), GNU coreutils (`sha256sum`, `od`, `tr`, `sort -V`, `tail`, `mktemp`, `cp`, `mv`, `rm`, `mkdir`, `chmod`, `uname`), `grep`, and `sed`; provisioning PostgreSQL from the host additionally needs `psql`/`createdb`. Optional `GITHUB_TOKEN` only helps GitHub API rate limits. The bundled `deploy/docker-compose.yml` contains only the `mail` service (no PostgreSQL service); set `DATABASE_URL` to a host reachable from inside the container as explained in `.env.example` and [docs/deployment.md](docs/deployment.md), and never expose PostgreSQL publicly.

```bash
# Deploy the latest stable GitHub Release (GitHub's releases/latest skips -rc prereleases)
./update.sh

# Deploy a specific immutable release tag (replace vX.Y.Z with the target tag)
./update.sh vX.Y.Z

# Show the active release, locally cached versions and active binary SHA-256
./update.sh status

# Roll back to a previously deployed version, or to the pre-versioning snapshot
./update.sh pre-tags

# Read-only post-deploy health, container, port and log checks for this deployment directory
MAILGO_DIR="$PWD" ./smoke-check.sh
```

`smoke-check.sh` defaults `MAILGO_DIR` to the directory containing the script; from any other deployment directory pass `MAILGO_DIR="$PWD"` as shown (and likewise set `MAILGO_DIR` for `update.sh` if invoking it outside its own directory) so release/version/log checks point at your real deployment directory. The root `Dockerfile` source-build path is separate from this release-binary Compose workflow; see [docs/deployment.md](docs/deployment.md) for its explicit `docker build`/`docker run` usage.

What `update.sh` does:

- Resolves the target tag and host architecture (`uname -m`: `x86_64`/`amd64` -> `amd64`, `aarch64`/`arm64` -> `arm64`; unsupported architectures fail clearly), downloads the matching `mail-server-linux-$ARCH` and `checksums.txt` from the GitHub Release, verifies the exact asset entry in `checksums.txt` and the ELF header, and caches them under `releases/<tag>/mail-server-linux-$ARCH`. Cached versions are re-verified before reuse. Set `GITHUB_TOKEN` only if GitHub API rate limits require it.
- On the first versioned run it saves the previous binary once under `releases/pre-tags/mail-server-linux-amd64` (legacy snapshot filename on every architecture).
- Atomically replaces the legacy active path `mail-server-linux-amd64` with the host-architecture binary for `Dockerfile.runtime` compatibility, rebuilds the Compose service (`docker compose up -d --build`) and polls `/healthz` up to 25 times at 2-second intervals. On success it records the tag in `current-release` and prunes old `releases/v*` directories beyond `MAILGO_KEEP_RELEASES` (default 5), always keeping the active and previous release.
- If health checks fail, it prints the manual rollback command. With `MAILGO_AUTO_ROLLBACK=1` it rolls back automatically only when the previous arch-specific cached binary (or legacy `pre-tags` snapshot) exists in `releases/` and differs from the target, and disables the auto-rollback flag during the rollback so two versions cannot bounce in a loop.

Rollback notes:

- Database migrations are forward-only and expand-only (new tables, columns with defaults, indexes and triggers). Rolling the binary back to a previous release is safe; keep the new table, columns, indexes and triggers in place. Do not drop or rename them in the same release that stops using them.
- To roll back, deploy the previous version (`./update.sh vX.Y.Z`, or `pre-tags` for the pre-versioning snapshot), run `MAILGO_DIR="$PWD" ./smoke-check.sh` from the deployment directory, then fix forward with a new patch tag. Never rewrite an existing tag or release.
- After deployment, verify with `MAILGO_DIR="$PWD" ./smoke-check.sh`, check the admin console (queue, backups, notification channels), and send/receive a test message locally and externally to confirm Inbox/Sent delivery and that the outbound queue drains.

## License

MailGO is released under the [MIT + No Capture License (MITNC-1.1)](LICENSE), a source-available license (not OSI open source). See `LICENSE` for the full terms.
