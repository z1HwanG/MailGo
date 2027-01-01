# Changelog

This project follows semantic versioning (`vMAJOR.MINOR.PATCH`) and immutable Git tag releases.
GitHub Actions publishes release notes from the matching version section below and appends grouped commits since the previous tag.

## [Unreleased]

### Security
- **Webmail and admin CSP**: added a `Content-Security-Policy` response header that blocks inline scripts and eval, while allowing same-origin assets, the inline styles used by the existing UI and the sandboxed message view, and the message view's opt-in remote images.
- **Digest-pinned Docker base images**: pinned `golang:1.26-alpine` and `alpine:3.21` in `Dockerfile` and `deploy/Dockerfile.runtime` to their official multi-architecture index digests (`linux/amd64` and `linux/arm64`), retaining the readable tags and documenting manual refresh steps without changing build behavior.
- **Pinned GitHub Actions**: pinned the GitHub Actions used by `.github/workflows/build.yml` to immutable 40-character commit SHAs (`actions/checkout` v7.0.1, `actions/setup-go` v7.1.0, and `actions/upload-artifact` v7.0.2) with exact SemVer comments for Dependabot updates and no workflow behavior changes.

### Added
- **Linux arm64 build and deployment support**: GitHub Actions and Gitea workflows now cross-compile both `linux/amd64` and `linux/arm64` static binaries with the same version ldflags, per-commit artifacts and immutable GitHub Releases publish both `mail-server-linux-amd64` and `mail-server-linux-arm64` with `checksums.txt`, and `update.sh` detects the host architecture (`x86_64`/`amd64` or `aarch64`/`arm64`), downloads and verifies the matching asset, and caches it per architecture while preserving the legacy active filename for `Dockerfile.runtime` and legacy `pre-tags` rollback snapshots.

### Changed
- **HTTP server timeouts**: the embedded HTTP server now sets `ReadTimeout` (2m), `WriteTimeout` (2m) and `IdleTimeout` (60s) next to the existing 10s `ReadHeaderTimeout`, so slow request bodies and idle keep-alive connections are reaped instead of holding server resources. Long transfers keep their own budget: authenticated attachment uploads extend the read deadline to 10m and the write deadline to 12m, attachment and backup archive downloads renew the write deadline on every write so a progressing transfer is not truncated, and the long-running backup create, verify and restore requests get a 30m write budget. Authentication, upload size limits and response contents are unchanged.
- **README as a short entry point**: rewrote the README to focus on positioning, supported scope, deployment prerequisites, a source-backed comparison with mailcow, Stalwart, and maddy, and quick-start links, while moving detailed feature behavior, configuration, API, metrics, and recovery details to the new `docs/features-reference.md`.
- **Clean-checkout smoke check command**: updated documented `smoke-check.sh` invocations to use `sh`, avoiding permission errors on checkouts where the tracked script is not executable.
- **Release and deployment documentation split**: moved the detailed release/deployment chain, server layout, `update.sh` behavior, and rollback procedure from `AGENTS.md` into the canonical English `docs/release.md`, while keeping policy rules and quality gates in `AGENTS.md` and updating contributor, README, deployment, and pre-release audit cross-references without changing release policy.

### Fixed
- **Root Dockerfile user creation**: renamed the runtime account created by `Dockerfile` from `mail` to `mailgo` to avoid colliding with Alpine's built-in `mail` user, while preserving numeric UID/GID `10001:10001`, non-root execution, and the existing entrypoint.
- **Mobile admin layout**: the admin console now uses the dynamic viewport height and shrinkable flex sizing on mobile so the content area scrolls instead of being clipped, and the admin tab strip renders below the page title/actions header on small screens.

### Removed
- **Unused admin package and Redis setting**: removed the unreferenced `internal/adminapi` package and the unused `REDIS_URL` configuration setting and runtime snapshot entry, with no runtime behavior change.

## [0.0.11] - 2026-12-30

### Security
- **Authentication hardening**: failed logins on Webmail, SMTP submission (587), and IMAP are persisted to PostgreSQL for auditing and per-IP/per-account throttling that survives restarts; IMAP and SMTP record the actual TCP peer address, Webmail defaults to the direct peer and honors forwarded headers only from explicitly configured `TRUSTED_PROXY_CIDRS`, and IMAP returns `NO [UNAVAILABLE]` / SMTP 451 when throttled. Per-account hourly send limits (`SEND_LIMIT_PER_HOUR`, default 100, `0` disables) are enforced on Webmail send and SMTP submission in the same transaction as quota checks and delivery/enqueue (serialized per account, counted only on successful commit), returning HTTP 429 or SMTP 452 and emitting a security alert notification when exceeded.
- **Backup archive protection**: when encryption is enabled, plaintext ZIP archives are never written under `BACKUP_DIR`, downloads and offsite hooks receive ciphertext, and runtime configuration snapshots omit secrets from unencrypted archives and never include the backup decryption key. Legacy plaintext archives remain supported for backward compatibility.

### Added
- **Real-service CI E2E and deployment documentation**: GitHub Actions `test` now runs a bounded loopback-only real-service E2E step after the serial PostgreSQL-gated tests (using a fresh isolated `mailgo_e2e_*` database, temporary CA/SAN certificate, isolated `.example` users and clean environment), building and launching the native Go binary to verify bootstrap/admin/user creation, Webmail sessions, SMTP submission STARTTLS multi-recipient Chinese subject/body with a >=2 MiB binary attachment SHA-256, IMAPS certificate/hostname-verified fetch/move/EXPUNGE, Webmail API send/attachment download, Sent/Inbox consistency, queue drain with zero failed/unfinished jobs, and exact Maildir/index consistency before `build` can run. Added tracked `deploy/.env.example` covering every runtime env key with safe placeholders, English canonical deployment guide with supported/unsupported capability matrix and production readiness checklist, linked Chinese beginner supplement under `docs/zh-CN/`, README feature matrix/readiness guidance, and static env/docs consistency tests.
- **Operational Prometheus metrics and opt-in alerts**: protected `GET /metrics` (admin auth plus `ADMIN_ALLOW_IPS`/`TRUSTED_PROXY_CIDRS`, leaving `/healthz` unchanged) exposes PostgreSQL-aggregated unfinished/oldest-wait/failed queue gauges, real data/Maildir/backup filesystem free bytes/percent with explicit collection-success signals, process-loaded leaf certificate `NotAfter` distinguished from unconfigured, and sidecar-persisted manual/scheduled backup outcome, last success time, and sidecar-backed upload success/failed/timeout/disabled/unknown states without scanning Maildir on scrape. Optional notifications through already-enabled `notify` channels (default off via `OPS_ALERTS_ENABLED=false`) cover queue backlog (`>=100`) and oldest wait (`>=30m`), disk free space (`<=10%`), loaded certificate expiry (`<=14d`), local backup failure, and upload failure/timeout, with configurable thresholds, disabled/unknown/normal/firing states, hourly per-category cooldown and one recovery notification per episode, and non-sensitive fixed messages sent asynchronously outside requests, delivery workers, and backup locks. Non-secret `OPS_ALERT*` settings are added to the reference-only recovery whitelist.
- **Delivery failure notifications (DSN)**: final failed/partial outbound queue jobs now generate at most one local `multipart/report; report-type=delivery-status` notification to the local envelope sender's INBOX, with readable text, per-recipient machine-readable statuses and reasons, original Subject/Message-ID when available, and loop-prevention headers. Structured failure history is persisted in an expand-only `outbound_bounces` table in the same lease-protected transaction as the terminal result before spool cleanup; partial notifications list only accumulated failed recipients with non-contaminating diagnostic attribution. Each snapshot gets a one-time persisted random identity and render metadata used for deterministic Message-ID/MIME boundary/dedicated Maildir filename content across retries and hostname changes (so restored Maildir with reused queue IDs cannot collide), full-content verification, atomic tmp-fsync hard-link publishing without partial `new/` files (retryable error when hard links are unavailable), exact trace reuse, safe suppression of corrupt/missing files without blocking later pending bounces, ambiguous-commit recovery, hidden unpublished/cancelled DSNs during normal Webmail sync while explicit restore reindexing and ordinary mail indexing keep working, and safe admin retry/delete convergence with active leases or expired leases. Manual retries never duplicate notifications, historical/legacy permanent-history jobs are not backfilled, and empty/non-local/auto-generated/`multipart/report` originals are suppressed without creating outbound queue jobs or including original bodies/attachments/credentials. Archives exclude unpublished/cancelled/deleted-queue dedicated DSN files by exact owner/path index checks without relying on queue tables while retaining delivered/restored DSNs and ordinary unindexed mail, and one broken user directory no longer blocks later pending bounce deliveries in the same bounded pass.
- **Encrypted backups, offline config extraction, offsite upload hooks, and runtime configuration snapshot**: optional `BACKUP_ENCRYPTION_KEY` streams new backups directly into authenticated `AES-256-GCM` `.zip.enc` archives using `PBKDF2-HMAC-SHA256` (Go standard library), rejects missing/wrong keys, corruption, and truncation before live data changes, and keeps legacy plaintext `.zip` archives restorable. The same binary provides an offline `backup-extract-config <archive-path> <new-output-path>` subcommand dispatched before config/DB/listener startup; it reads the key only from `BACKUP_ENCRYPTION_KEY`, verifies the full archive and manifest, writes a new exclusive `0600` snapshot file without overwriting or logging contents, and never applies configuration. Optional `BACKUP_UPLOAD_COMMAND` invokes an absolute executable hook with only the absolute archive path (ciphertext when encrypted), a restricted environment, and `BACKUP_UPLOAD_TIMEOUT`, recording sanitized success/failure status in sidecar files and logs without losing the local archive. Archives include a whitelisted `config/runtime.json` snapshot (secret settings only in encrypted archives, never `BACKUP_ENCRYPTION_KEY`) for bare-metal recovery; README documents executable Linux recovery steps, archive scope, key custody/rotation, and login/DKIM verification boundaries. PostgreSQL-gated integration tests cover encrypted Handler verify/restore into an empty isolated schema, login, old-message read, and restored per-domain DKIM signing.
- **Webmail version display**: the running MailGO version is injected into the binary at build time, exposed at `GET /api/version`, and shown in the login footer and sidebar.
- **Admin API hardening**: `ADMIN_TOKEN` now accepts multiple comma-separated tokens for zero-downtime rotation, and optional `ADMIN_ALLOW_IPS` restricts `/api/admin/*` access to configured IPs/CIDRs.

### Changed
- **Restrained Webmail motion**: interaction CSS transitions use shared 120/180/240ms ease-out/ease-in-out tokens; continuous loading loops derive their period from `calc(var(--motion-slow) * 5)` (shared `--ease-linear` for spinner/sweep, gentle `--ease-in-out` for skeletons), and `prefers-reduced-motion: reduce` finishes transitions and numeric updates immediately; only the mailbox usage number/bar and overview KPIs tween changed values over 360ms with tabular numerals, while reading-pane/workspace switches fade and deleted or moved messages refill the list with 180ms opacity/transform transitions whose classes and offsets clean up on completion, cancel, or hide without delaying DOM updates or J/K navigation (copy feedback keeps its readable 1500ms state).
- **Admin feedback and sensitive fields**: Webmail notification channel addresses, secrets, and tokens are masked by default with keyboard-accessible show/hide toggles that reset on channel switch, save, or reload; DNS records, invite codes, and push addresses provide explicit copy actions with accessible success/failure feedback, remote admin actions prevent duplicate submission with pending/completion states and safe failure rollback, related admin pages wait for pending mutations before fetching fresh state, and backup creation or domain batch updates refresh only affected data while preserving unrelated edits.
- **Webmail interface simplification**: the sidebar account menu now consolidates mailbox switching, theme, password change, and logout actions; the message list replaces duplicate count badges and filter chips with a single range summary and native filter select; default admin page subtitles and decorative background and compose glow were removed, and overview stat cards were compacted.
- **Admin layout and table readability**: all six admin pages share one left baseline for titles, navigation tabs, and cards, with card text indented one level; the queue table keeps status and action columns readable, badges and IDs unwrapped, actions in one row, and long addresses/errors on their own lines; the notification form is limited to a left-aligned 640px single column with equal channel cards and backup-style field spacing; the reading empty state sits higher with a smaller icon while keeping all shortcuts; spacing and corner radii now use shared scale tokens, and IDs, DNS records, queue fields, usage values, and statistic numbers use monospace/tabular alignment.
- **Webmail status and detail polish**: the admin overview labels stored configuration values and database statistics without claiming live SMTP/IMAP probes, DNS checks show the current run's timestamp and scope without implying stored history, message lists show sender display names (including quoted and RFC 2047 encoded names, with supported legacy charset decoding) and newly generated MIME summaries strip only confident leading header blocks (existing cached previews are not migrated) while escaped first-sentence previews avoid abbreviation/numbered-list false breaks and preserve body/forwarded labels, theme/password/attachment controls use shared outline SVG icons instead of emoji, default avatars use a contrast-checked blue-purple palette, and empty mail lists, queues, backups, users, and domains point to accurate available next actions.

### Fixed
- **Webmail version display**: version labels now show tagged releases (for example `v0.0.10`) unchanged and display `dev` / `dev-<sha>` development builds without a misleading `v` prefix.
- **Delivery durability**: local Maildir delivery, flag renames, moves, and staged removals now fsync the parent directory after rename so an acknowledged message survives a sudden crash; fault-injection tests cover commit failure cleanup and 451 responses.

## [0.0.10] - 2026-12-28

### Changed
- **Webmail local-delivery quotas**: `POST /api/send` now enforces each local recipient's mailbox quota using current usage, pending queue reservations, and the actual MIME size. Delivery at the quota boundary succeeds, while an over-quota message fails with HTTP 507 before enqueue; self-sends reserve both the Inbox and Sent copies.

### Fixed
- **Draft attachment persistence**: reopening a draft now restores its attachments, subsequent saves and sends keep them, removing an attachment marks the draft dirty, and forwarding includes the original attachments or reports a loading error.
- **Reply-all Cc handling**: Reply-all now populates the original Cc recipients while excluding the current account and deduplicating addresses.
- **Quoted recipient display names**: Webmail and the send API now preserve commas inside quoted display names and reject unparseable recipients instead of silently dropping them.
- **Backup restore metadata**: restores now preserve user quotas and empty custom folders, and new backups retain persisted message flags such as `\Answered`; older backups remain restorable with the available filename-derived flags.
- **IMAP dynamic `*` sets**: STORE, COPY, MOVE, UID EXPUNGE, SEARCH, and their UID forms now resolve a standalone `*` to the current maximum sequence number or UID.
- **IMAP APPEND and COPY compensation**: failed metadata inserts now remove the newly written Maildir file and return an error instead of leaving an orphan or reporting a partial success.
- **Invalid quota updates**: the admin user-update API and UI now reject empty, zero, and negative `quota_mb` values without reporting success.
- **DKIM signer cache invalidation**: deleting or recreating a domain now clears its cached signer so signing configuration and the admin DNS guide and DNS check stay consistent.
- **SMTP message-size boundary**: SMTP now accepts messages up to and including 25 MiB, rejects larger messages with 552 before delivery whether or not `SIZE` was declared, and no longer silently truncates oversized DATA.
- **Backup/restore coordination**: backups and full restores now share one cancellable gate across database export/restore, Maildir staging and commit, folder creation, and reindexing, preventing mixed snapshots.
- **Outbound DATA-stage failures**: permanent 5xx DATA responses now fail the accepted recipients without retrying; temporary 4xx responses and lost connections remain retryable.
- **Partial queue diagnostics**: final partial jobs retain permanent rejection reasons across later successful retries without accumulating temporary errors or duplicating SMTP text.
- **Draft search results**: opening a matching draft from Drafts search results now opens the draft editor, while clearing the search preserves the existing behavior.

## [0.0.9] - 2026-12-27

### Changed
- **Streaming IMAP FETCH**: `ENVELOPE`, `BODYSTRUCTURE` (and non-extended `BODY` structure), and `BODY`/`BODY.PEEK` sections (including `HEADER`, `HEADER.FIELDS`, `MIME`, `TEXT`, nested part paths, and `<offset.size>` partial ranges) now stream from Maildir instead of buffering the whole message. `BODYSTRUCTURE` counts sizes and lines while streaming, and body sections measure the exact partial length before writing the response literal.

### Fixed
- **IMAP non-PEEK FETCH auto mark-seen**: The message file is opened and its requested content is streamed before an unseen message is renamed for `\Seen`, so fetching body content no longer fails by reopening the old Maildir path after flag synchronization.
- **Webmail repeated opens with large attachments**: Parsed message views, including exact decoded attachment sizes, are reused from a bounded per-account cache while the underlying Maildir file is unchanged. Reopening a message no longer rescans or transfer-decodes its attachment bodies, while cold reads and attachment downloads keep the existing exact-size and streaming contracts.
- **Maildir flag synchronization write-back protection**: Web and IMAP read/star updates are written back only when Maildir filename synchronization succeeds and the database path has not changed. If either condition fails, the previous state is retained. Explicit flag operations return the corresponding error, while automatic read-state updates and bulk refreshes log failures.
- **Persistent per-mailbox UIDNEXT**: IMAP `SELECT` and `STATUS` now read a persisted per-mailbox next-UID value instead of deriving it from remaining messages, so deleting the highest-UID message or emptying a mailbox no longer reports a regressed `UIDNEXT`. A database trigger advances the same value for inserted and moved messages across SMTP, IMAP, Webmail, restore, and message-move paths, and the new expand-only migration backfills existing mailboxes without changing `UIDVALIDITY`.
- **Maildir mutation consistency and error propagation**: Web and IMAP flag, move, and delete operations now pair reversible Maildir file changes with path-checked metadata updates, compensate files when database writes fail, and return errors without false success when any step fails, including post-commit cleanup failures. Maildir filenames and flags remain backward-compatible, while file/index orphans are logged for reconciliation.
- **One-time initial administrator bootstrap**: `BOOTSTRAP_ADMIN_*` creates the administrator and INBOX atomically only when the server starts with an empty user database, and a persistent marker prevents repeated initialization of an empty database. Existing deployments, disabled or demoted administrators, and deleted administrators are skipped on restart and are never restored, promoted, or reset automatically. Starting with an empty database without the variables does not write the marker, so later configuration can still complete first-time initialization.
- **Partial temporary failures during outbound delivery**: When some recipients at the same domain are temporarily rejected while the connection remains usable, other recipients continue receiving the message, and confirmed successful addresses are excluded from retries.
- **Webmail draft autosave races**: close, send, and discard serialize and lock the composer while an autosave finishes; close saves the latest edits and keeps the dialog on failure, send waits for the existing save and uses its latest draft ID without creating an extra draft, and stale responses from an old compose session cannot overwrite a new one.

## [0.0.8] - 2026-12-27

### Changed
- **Unified three-pane mailbox visuals**: The sidebar, message list, and reading pane now share consistent radii, borders, spacing, and page padding for a clearer visual hierarchy.
- **Notification page layout fixes**: Notification channel cards use consistent heights, and names, descriptions, and status text are truncated to one line with consistent line height. Multi-input channels such as Feishu, Telegram, and DingTalk receive 12px row spacing so the second input no longer touches the row above.

### Fixed
- **SMTP 587 authenticated submission**: Fixed the signature mismatch between `session.Auth` and the `go-smtp` `AuthSession` interface that prevented EHLO from advertising `AUTH` after STARTTLS on port 587, which blocked mail clients from authenticating. `PLAIN` authentication is now offered only on the 587 submission endpoint after TLS completes; inbound port 25 and unencrypted connections neither advertise nor accept `AUTH`. Interface assertions and TLS/plaintext boundary tests were added.
- **Duplicate search clear buttons**: Hid the browser's native search clear icon and retained only the custom clear button. Clearing via the button, pressing Esc, or switching folders/quick views now cancels pending search debounce, clears the query, and resets the button. An accessible name and focus return to the search field were added.
- **Notification page height jumps**: Connection hints and all six channel field groups now use stacked single-cell grids. Inactive groups remain in place but are hidden from keyboard, pointer, and screen-reader interaction with `visibility: hidden`, `inert`, and `aria-hidden`. Switching among Bark, WeCom, DingTalk, Feishu, Telegram, and Webhook keeps the hint area, name, enable switch, first input, footer actions, and card bottom aligned; narrow screens expand naturally for the longest content and wrapping. The outdated subtitle that listed only four channels was corrected.

## [0.0.7] - 2026-12-27

### Added
- **Notification channel cards**: Notifications now use channel-card selection and add WeCom and DingTalk. Cards show dynamic connection hints and support Feishu/DingTalk signing secrets, enable switches, names, test sends, cancel, and save. Channel deletion removes only the selected channel's configuration while preserving the others.
- **Parallel multi-channel notifications**: Bark, WeCom, DingTalk, Feishu, Telegram, and Webhook can each be configured, named, enabled, and triggered concurrently. The UI supports saving all channels, testing one channel, and testing all enabled channels. Legacy single-channel settings migrate automatically.
- **Backup schedule settings**: Overview and Backup & Restore share one compact editor for auto-backup interval, retention count, and save. An interval of `0` disables automatic backups, and a retention count of `0` keeps full history. Empty and negative values are rejected, both pages read the latest persisted values, and duplicate submissions are blocked.
- **Invite-code usage counts**: Invite codes can be generated randomly and assigned a usage limit. A newly generated code always differs from the active code, and conflict checks run under a transaction lock so an old code's used count is never reset by mistake. The admin page groups invite-code usage limits with the global user cap, keeps labels visible, and shows used and remaining capacity. Unlimited codes (`0` allowed uses) still accumulate successful registrations and show "N used; unlimited".

### Changed
- **Registration domain dropdown**: The registration form now places the email-domain dropdown beside the local-part field and shows whether each domain is open.
- **Adaptive message body**: The message body now fills the remaining height, with tighter list and detail layouts.
- **Sidebar layout and workspace switch**: The "Mailbox / Admin" control is now a full-width, equal-segment switch with semantic icons below the MailGO brand row and is visible only to administrators. The native mailbox `<select>` is replaced by a lightweight custom dropdown with abbreviated full addresses, title text, initial avatars, a "Mine" marker, current selection check, keyboard arrow/Esc/outside-click handling, and dark/mobile support. It appears only in the mailbox workspace, retains managed-mailbox hints and one-click return to the user's own mailbox, aborts in-flight list requests on switch, and clears selection, detail, and search results.
- **Mailbox selector moved to the sidebar bottom**: The administrator mailbox switcher now sits at the bottom of the sidebar above the mailbox storage card, so folder scrolling and managed-mailbox hints do not interfere with it. It appears only in the mailbox workspace.
- **Admin navigation and account footer**: The six desktop admin sub-navigation items now move into the left sidebar as the same DOM with semantic line icons, filling the unused space. Mobile keeps a horizontally scrollable admin navigation inside the admin page and remains reachable from the sidebar drawer. Mailbox storage and account cards stay aligned at the bottom-left in both workspaces, scroll on short screens, label the managed mailbox in the storage bar, and derive avatar color from the login account.
- **Multi-device UI and admin experience**: Tightened form, card, and dark-mode details. On small screens, non-notification/backup admin tables become cards with field labels. Admin pages add loading progress and retry-on-failure handling. Fast tab switches or actions cannot render the wrong page or lose the mobile tab. Large HTML bodies reuse one parse for visibility checks and remote-image detection.
- **Simplified login and equal-height cards**: The login brand area now keeps only the icon and MailGO, removing background decoration, explanatory copy, preview cards, and the feature list. Login and registration cards share one height and scroll naturally on short desktop and mobile screens. Toasts are fixed at the bottom-right and respect mobile safe areas.
- **List, count, and quick-action improvements**: Improved message-list expansion and reading-pane overlap, right-aligned folder count badges, added icon buttons for Change Password and Sign Out, and added context menus for messages, multi-selection, folders, and admin tables.
- **Local star and read-state updates**: Star and mark-unread actions now update the message list and counts in place without a full reload, flicker, or lost scroll position. Removing a star under the starred filter removes the row in place and updates pagination and position data.
- **SMTP local delivery and Sent deduplication**: Local recipients and outbound delivery now share address normalization and duplicate removal. SMTP submission and local Sent-copy writes were made more consistent, and queued copies stream into the sender's Sent folder to reduce repeated parsing and memory use.
- **IMAP and outbound-queue optimizations**: IMAP list counts, IDLE polling, and sequence/UID range FETCH now use database range queries and aggregate counts instead of loading an entire folder. The outbound queue tracks concurrency by domain/relay key, excludes saturated channels, normalizes recipient addresses, and removes duplicates.
- **Search and message-summary caching**: Search escapes wildcards, avoids false matches on internal paths, and can use `pg_trgm` acceleration. Message-list previews, attachment markers, user quota, and message counts are maintained by database cache columns and triggers. The list API backfills legacy summary caches in batches and avoids reparsing bodies.
- **Attachment display and download integrity**: List and detail attachment markers read parsed summaries directly, attachment cards show complete sizes without decoding attachment bodies, and downloads stream the complete file. Errors abort the response record instead of silently truncating large attachments at 64 MiB.
- **Database 005 compatible migration and optional pg_trgm**: Added the repeatable `005_message_cache_stats.sql` migration with `schema_migrations` tracking and legacy-data backfill, plus message-query, pending-cache, domain/user/queue indexes and statistics triggers. MailGO tries to enable optional `pg_trgm` and fuzzy-search indexes and safely falls back to SQL queries when unsupported or unauthorized.
- **Backup serialization and restore safety**: Manual and scheduled backups are serialized and assigned unique archive names. Restore preflight checks archive paths, corrupt entries, and duplicate entries, rejecting unsafe archives. Manual and setting changes recalculate the schedule promptly.

### Fixed
- **Admin form and date display**: Fixed excessive whitespace caused by the generic form minimum width on registration-approval and administrator checkboxes in Users & Registration, and tightened alignment. The domain list's creation time now uses the complete `YYYY-MM-DD` format.
- **Deployment health check and automatic rollback**: Fixed the off-by-one boundary in `update.sh`'s 25th health check. Automatic rollback now verifies that the previous binary exists and differs from the target, and disables the auto-rollback flag during rollback so two versions cannot bounce in a loop.

## [0.0.6] - 2026-12-26

### Changed
- **Streaming backup restore writes**: Message restore now extracts and atomically replaces one file at a time instead of loading all message bodies into memory, and accurately distinguishes successful and failed files.
- **Concurrent outbound delivery**: The sender pool supports bounded concurrency and per-destination connection limits so a slow recipient server no longer blocks the entire queue.
- **Webmail body rendering**: Bodies now render automatically by content type, support adaptive HTML height, GBK/GB2312 decoding, and an 8 MiB truncation notice, and no longer overwrite each other between asynchronous list and body requests.
- **Registration domain selection**: The public registration-options API returns every configured domain and its open state. Closed registration still lists domains and explains that eligibility is checked on submit.
- **UI rendering performance**: Reduced background glow and panel blur costs while retaining the liquid-glass palette and improving compatibility with lower-end devices.

### Fixed
- **SMTP temporary failures and multi-recipient submission**: Recipient lookup and local-storage failures now return temporary status `451`. All recipients are classified before local metadata and outbound tasks are committed in one database transaction, and written message files are rolled back on failure.
- **Queue delivery result states**: Queue rows now record explicit outcomes for queued, delivering, waiting retry, delivered, partial, failed, and legacy unknown. Permanent rejection of every recipient is shown as failed, and legacy successful rows are migrated to the correct state.
- **Queue state consistency**: Remaining recipients, retry count, last error, and next delivery time are written in one database update. Message files are cleaned up only after the result is persisted.
- **Queue retries retain original messages**: Recipients that fail local delivery temporarily remain eligible for retry. Messages that reach the automatic retry limit retain their original file, so manual Retry remains available in the admin console.
- **Local-user lookup errors**: Database lookup failures leave messages queued for retry instead of misclassifying local recipients as external addresses, and the SMTP recipient stage returns a temporary error.
- **Queue claim and retry mutual exclusion**: Queue jobs use claim tokens and leases so only the current worker can commit a result. In-flight jobs cannot be retried or deleted, and successfully delivered jobs cannot be retried.
- **Historical queue recipients**: The original recipient list is stored separately. Retries shrink only the pending set while the admin console continues to show the full delivery record and live state.
- **Database restore transactions**: Account, domain, and setting restores commit in one transaction, so failures cannot leave partial updates.
- **False backup-restore success reports**: A message-file write failure now returns an incomplete status with failed and actual successful counts instead of reporting full success.
- **Backup integrity validation**: Backup manifests and archive entries are checked in both directions; missing files, unlisted files, and duplicate entries cause restore rejection.
- **Message indexing after restore**: Restore processes only files actually restored and recomputes title, sender, size, folder, and flags. A message is counted as indexed only after full indexing succeeds; temporary files are counted separately as skipped. The admin console shows verifiable restore and indexing counts.
- **Idle queue scheduling**: Workers refill an available delivery slot immediately after completing a delivery instead of waiting for the next 15-second poll.

## [0.0.5] - 2026-12-26

### Added
- **New-mail notifications**: Added Bark, Feishu bot, Telegram Bot, and generic Webhook channels. The admin Notifications page can configure, save, and send test notifications. Queue local delivery and inbound SMTP both trigger notifications.
- **Domain DNS lookup checks**: Domains & DNS can run one-click MX, SPF, DKIM, and DMARC checks and show expected versus actual values.
- **DKIM key management**: Administrators can generate or rotate a 2048-bit DKIM key per domain and retrieve the public TXT record.
- **MITNC-1.1 license**: Added the `LICENSE` file and license documentation in the README.
- **Reader navigation control**: Added a Previous / Current position / Next control to the reading toolbar and corrected `J`/`K` shortcut direction.

### Changed
- **Liquid-glass frontend**: The interface now uses an Apple-style liquid-glass material with background glow, refraction highlights, glass cards, and dialogs, with dark-mode and mobile support.
- **Login page redesign**: Added a new icon and left-side glass illustration layout. Registration asks only for the email local part and lets the user select an open domain.
- **Admin console and mailbox switching**: The admin entry moved to the top sidebar Mailbox / Admin switch, and the console uses a two-column layout with left sub-navigation and right content. The administrator mailbox switcher moved to the top of the sidebar with a Managed badge and Return to My Mailbox button.
- **Single source for registration availability**: Whether registration is open is controlled only by each domain's Allow option in Domains & DNS. Users & Registration now manages registration restrictions and bulk open/close actions.
- **Unified webmail outbound queueing**: Webmail messages to both local and external recipients enter one queue job for asynchronous delivery. Local recipients are delivered to Maildir by the queue worker, preventing inconsistent state after partial failures.
- **Application icon**: Updated the app icon, favicon, and login brand icon to `icon.svg`.

### Fixed
- **Message body view**: Plain-text-only mail now renders correctly in HTML view, and an empty HTML part falls back to plain text. Safe `<style>` blocks are retained while style-tag escape is prevented.
- **HTML compose/draft 403**: Reverse-proxy WAF XSS rules blocked requests containing HTML bodies. A server-side allowlist was added and is intentionally not distributed with the repository.
- **Duplicate delivery and queue stalls**: After a cross-domain partial success, only remaining recipients are retried. A 5xx rejection for one recipient removes only that address instead of blocking the whole batch.
- **Draft safety**: Failed sends no longer delete drafts. Draft updates write the new draft before removing the old one to avoid draft loss.
- **Account and permission security**: Disabled or pending accounts cannot log in through IMAP/SMTP. Changing a password while managing another mailbox changes the login account's password. Revoking administrator access, resetting a password, or changing a password invalidates affected old sessions. Port 587 now verifies that the envelope sender matches the authenticated account.
- **Reverse-proxy cookie security**: `X-Forwarded-Proto: https` is recognized so session cookies include the `Secure` attribute when accessed through an HTTPS reverse proxy.

## [0.0.4] - 2026-12-26

### Fixed
- **Relay recipient normalization**: Fixed `RELAY_HOST` delivery failures when recipients included a display name such as `Name <user@example.com>` or mixed-case addresses. MailGO now extracts bare addresses and lowercases them before delivery, with unit tests.

## [0.0.3] - 2026-12-26

### Fixed
- **Outbound retry-state persistence**: Fixed missing logs when updating the database failed after an outbound attempt. Retry count, `last_error`, and next retry time are now written more reliably to prevent inconsistent job state.

## [0.0.2] - 2026-12-26

### Added
- **Self-service registration**: Added per-domain registration, invite codes, administrator approval (`pending` accounts cannot log in), a total-user cap, reserved local parts, password-complexity rules, and per-IP rate limits. The login page now switches between login and registration.
- **Administrator mailbox switching**: Administrators can switch to any active mailbox from the sidebar without logging out, retain admin-console access, and return to the primary account. Disabling, deleting, or changing the status of an account invalidates related sessions.
- **User status column (expand-only)**: `users.status` was added with default `'active'` to represent pending, active, and disabled states.
- **Per-domain DKIM key management**: Added `domains.registration_enabled`, `domains.dkim_selector`, `domains.dkim_private_key`, and the `settings` table. Each domain can generate and rotate its own signing key.
- **DNS guidance and checks**: The admin console now provides copyable MX, SPF, DKIM, and DMARC guidance and live DNS verification with expected-versus-actual results.
- **Outbound queue management**: Added queue listing, delivery statistics, manual retry, and deletion of failed jobs.

### Changed
- **Security hardening**: Web session cookies are `HttpOnly`, and state-changing requests require a CSRF header. Public-repository CI permissions were minimized with `persist-credentials: false` and a dedicated write permission for the release job; Gitea Actions no longer uses a `pull_request` trigger.
- **Release workflow**: `AGENTS.md` documents the trunk-based branch model, dual-remote synchronization, L1/L2/L3 quality gates, and the automated release trigger.

## [0.0.1] - 2026-12-26

### Milestones 5-6: Secure reading, Webmail workspace, and modern frontend

- **Webmail workspace**: Rich-text compose (`multipart/alternative`), Cc/Bcc, reply-all/forward with automatic Bcc stripping, and inline quick reply. Drafts save manually or automatically every 45 seconds; Trash supports soft and permanent deletion.
- **Mail organization**: Stars, read/unread state, custom folders and moves, bulk actions, pagination, unread/starred quick views, and keyword search.
- **Account and admin console**: Self-service password changes and quota visibility. The admin console provides Overview, Users, Domains & DNS, Outbound Queue, and Backups, including copyable DNS records, queue retry, backup validation, and restore.
- **Security**: Sandboxed HTML email rendering with scripts, forms, and remote resources blocked, a plain-text switch, a remote-image privacy switch, CSRF header validation, and `BOOTSTRAP_ADMIN_*` behavior that never resets an existing password.
- **Frontend experience**: No Node build step, light/dark themes, toasts and dialogs, drag-and-drop attachments, keyboard shortcuts (`C`/`/`/`R`/`J`/`K`/`Esc`), and responsive mobile layout.
- **Operations and delivery**: GitHub and Gitea mirror synchronization, GitHub Actions tests and immutable tag builds, Gitea Actions tests and compilation on the self-hosted Gitea runner, and an `update.sh` with versioned directories and pinned-version rollback.
