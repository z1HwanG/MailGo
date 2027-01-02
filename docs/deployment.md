# MailGO Deployment Guide

This is the canonical English deployment guide for MailGO. A beginner-oriented Chinese
supplemental guide is available at [docs/zh-CN/deployment.md](zh-CN/deployment.md); if the
two disagree, this English document wins. Project overview lives in
[README.md](../README.md). Architecture details, the full environment variable reference, API
examples, and recovery steps live in [docs/features-reference.md](features-reference.md).

## Supported and unsupported capabilities

| Area | Supported | Not built in / limits |
|---|---|---|
| SMTP inbound :25 | Local-recipient delivery, SPF/DKIM/DMARC verification and annotation, opt-in DMARC `p=reject` enforcement, optional DNSBL rejection, no open relay | Remote relay for unauthenticated clients; automatic DNS/PTR setup |
| SMTP submission :587 | AUTH PLAIN only after STARTTLS, envelope sender must match the authenticated account, local/remote recipients, Sent copy, hourly send limit | Plaintext AUTH, OAuth2/XOAUTH2, automatic remote DSNs |
| IMAP | IMAP4rev1 on :143 (STARTTLS when TLS is configured) and implicit TLS on :993; LOGIN/AUTH PLAIN, SELECT, LIST, STATUS, APPEND, FETCH, STORE, SEARCH, EXPUNGE, COPY, MOVE, IDLE | IMAP `RENAME` is not supported; SASL mechanisms other than PLAIN; POP3 is not provided |
| Webmail / admin HTTP | Embedded Webmail and admin API on `HTTP_ADDR` (plain HTTP by default), PostgreSQL-backed cookie sessions, CSRF protection, `GET /healthz` | Native HTTPS listener on `HTTP_ADDR`; terminate TLS with a trusted reverse proxy |
| Accounts / domains | Admin-created accounts and domains, optional self-registration with invite/approval/cap/rate limits, per-domain DKIM keys, DNS guidance and live DNS checks | Automatic registrar/DNS record creation |
| Outbound mail | PostgreSQL-persistent queue, direct MX delivery with STARTTLS or relay via STARTTLS + PLAIN auth, retries/backoff, manual retry/delete | Built-in high-availability clustering |
| Delivery failures | At most one local `multipart/report` DSN to the local envelope sender's INBOX, stored/indexed like local mail | Remote DSN generation or forwarding; historical queue jobs are not backfilled |
| Backups / restore | Scheduled/manual archives, encrypted-by-default `.zip.enc` (explicit plaintext opt-in), offsite upload hook, verify/stage/restore with Maildir reindex, bare-metal encrypted archive recovery | Native S3/object-storage client (use `BACKUP_UPLOAD_COMMAND`); automatic backup of queue/spool, external TLS/DKIM key files, or the upload hook executable |
| Monitoring | Admin-protected Prometheus `GET /metrics` (queue, disk, currently served leaf certificate, backup/upload states); opt-in cooldown-limited alerts through enabled notify channels | Unauthenticated public metrics; built-in Prometheus/Grafana or metrics UI panel; email-specific alert channel; alert state/cooldown is per process (in memory) |
| Platforms | Linux x86_64/amd64 and aarch64/arm64 are supported deployment targets with prebuilt release binaries (`mail-server-linux-amd64`, `mail-server-linux-arm64`) and real disk metrics via `statfs`; `update.sh` selects the host architecture automatically. Windows builds use `GetDiskFreeSpaceExW` | Disk metrics report explicit collection failure on other architectures/operating systems; unsupported host architectures fail clearly in `update.sh`; external mail client/platform compatibility is not exhaustively certified |

## Recommended deployment: Docker Compose with a PostgreSQL service

The repository ships `deploy/docker-compose.yml` and `deploy/Dockerfile.runtime`. The bundled
Compose file defines only the `mail` service: it packages the verified prebuilt release binary
stored at the legacy active filename `mail-server-linux-amd64` (its contents match the host
architecture, amd64 or arm64) into a small Alpine runtime via `Dockerfile.runtime` (it does
not compile Go source), reads `.env`, maps SMTP/IMAP/Webmail ports, mounts `./data/maildir`,
`./data/backups`, and `./data/spool`, and binds the Webmail HTTP port to
`127.0.0.1:18080:8080`. It does **not** start or expose PostgreSQL: provision PostgreSQL 17
separately (a managed/private instance, a private Compose service you add, or a server panel's
PostgreSQL service), keep it off the public Internet, and make it reachable from the `mail`
container.

### 1. Prepare the host and files

1. Use a stable Linux server (x86_64/amd64 or aarch64/arm64) with persistent storage for `deploy/data/maildir`,
   `deploy/data/backups`, and the external PostgreSQL data directory. Do not store mail in
   the container's writable layer.
2. Install the tools needed by the deployment scripts and sample commands: Docker Engine with
   the Compose v2 plugin (`docker compose`), `curl`, `python3` (used by `update.sh` to parse
   GitHub release JSON and by `smoke-check.sh` for SMTP/IMAPS socket checks), `openssl` (to
   generate `ADMIN_TOKEN`/`BACKUP_ENCRYPTION_KEY` and, if needed, a test certificate), GNU
   coreutils (`sha256sum`, `od`, `tr`, `sort -V`, `tail`, `mktemp`, `cp`, `mv`, `rm`, `mkdir`,
   `chmod`), `grep`, and `sed`. `update.sh` also uses POSIX `sh` built-ins/utilities such as
   `dirname`, `basename`, `cat`, `ls`, `uname`, and `sleep`. PostgreSQL client tools (`psql`/`createdb`)
   are additionally needed
   if you initialize the database from the host. Optional `GITHUB_TOKEN` is only for GitHub API
   rate limits. The native systemd path also needs a service manager (`systemd`) and a TLS
   reverse proxy such as Nginx/Caddy/OpenResty for Webmail HTTPS.
3. Place the release binary for the host architecture beside `deploy/docker-compose.yml`
   under the legacy active filename `mail-server-linux-amd64` expected by `Dockerfile.runtime`:
   on x86_64/amd64 hosts download `mail-server-linux-amd64`, on aarch64/arm64 hosts download
   `mail-server-linux-arm64`, verify its exact line in `checksums.txt`, and save it as
   `mail-server-linux-amd64` (or run `update.sh`, which performs this selection, verification,
   and placement automatically). The bundled Compose build only builds the runtime image from
   this binary. Building from Go source through the root `Dockerfile` is a separate path
   documented below; it is not what `docker compose up --build` in `deploy/` does.
4. Copy `deploy/.env.example` to `deploy/.env` and set `chmod 600 deploy/.env`. `.env` is
   ignored by Git; `.env.example` is safe to keep tracked. Never commit real credentials or
   private keys.
5. Generate a long random `ADMIN_TOKEN` (for example `openssl rand -hex 32`). Set
   `DATABASE_URL` with a host reachable **from inside the mail container** and replace
   `REPLACE_WITH_DATABASE_HOST`; do not leave `localhost`/`127.0.0.1` (inside the container that
   is the mail container itself, not the Docker host). Use the Docker host's private address
   with a `host-gateway` entry or a host/private database name/IP reachable from containers; use
   a Compose service name only when you add a PostgreSQL service to the **same** Compose
   network/project. Choose `sslmode` to match your actual database certificate setup:
   `require`/`verify-full` with a CA outside a trusted private network, or `disable` only on a
   trusted private network. Never publish PostgreSQL to the public Internet. Keep
   `MAIL_HOSTNAME` as the real mail hostname matching DNS and TLS.
6. For production TLS, mount your certificate chain and private key into the container and
   set `TLS_CERT_PATH` / `TLS_KEY_PATH` to their container paths. The bundled Compose file
   has no certificate volume; add a local Compose override (do not rely on changes to an
   operator-managed production `docker-compose.yml` that `update.sh` must not overwrite),
   for example:
   ```yaml
   services:
     mail:
       volumes:
         - ./certificates:/etc/mailgo/tls:ro
   ```
   Set the two TLS paths in `.env` to `/etc/mailgo/tls/fullchain.pem` and
   `/etc/mailgo/tls/privkey.pem`. Leaving them empty starts without STARTTLS/IMAPS and is
   only for initial local testing, never for public exposure. Mount the dedicated directory
   rather than individual files so atomic replacements are visible in the container. MailGO
   reloads a replaced pair for new connections without a restart: new TLS handshakes and
   `/metrics` or alert snapshot reads check the files at most once every 10 seconds (there is
   no fixed background polling), keep serving the last valid pair and log a security event if
   a renewal file is missing, corrupt, or mismatched, and retry on later checks.
7. For backups, set a random `BACKUP_ENCRYPTION_KEY` (at least 16 bytes, ideally
   `openssl rand -hex 32`) and store it offline, separate from the archive directory. Without
   that key, MailGO refuses to create new backups; only set `BACKUP_ALLOW_PLAINTEXT=true` if you
   explicitly accept plaintext archives that contain password hashes and DKIM private keys in the
   clear. Optional `BACKUP_UPLOAD_COMMAND` must be an absolute executable path visible inside the
   container; mount the upload helper and configure its path if using the offsite hook with Compose.
8. Optional first-start bootstrap: on a brand-new empty database, set both
   `BOOTSTRAP_ADMIN_EMAIL` and `BOOTSTRAP_ADMIN_PASSWORD` once to create the initial admin
   account and INBOX. Remove both variables from `.env` after first login; the bootstrap
   marker also prevents re-creation on later restarts.

### 2. Start and verify locally

```bash
cd deploy
docker compose up -d --build
curl -fsS http://127.0.0.1:18080/healthz
# Expected body: ok
MAILGO_DIR="$PWD" sh ./smoke-check.sh   # read-only health/container/port/log check for this directory
```

`smoke-check.sh` defaults `MAILGO_DIR` to its own script directory; when running it from
another deployment directory, pass `MAILGO_DIR="$PWD"` as shown so container log checks and
`current-release` reporting use your real directory. The same applies to `update.sh` when run
outside its own deployment directory (`MAILGO_DIR=/path/to/deploy ./update.sh ...`).

Open the Webmail/admin UI through your HTTPS reverse proxy (or a local SSH tunnel to
`127.0.0.1:18080` during setup). Log in as the bootstrap admin (or an admin you created),
create your domains and mailboxes in the admin console, generate per-domain DKIM keys under
Domains & DNS, and copy the displayed MX/SPF/DKIM/DMARC guidance into your DNS provider.
The bundled Compose maps Webmail to host loopback port `18080`; terminate HTTPS on a reverse
proxy and forward to it instead of exposing plain HTTP publicly.

### Building from source with the root Dockerfile (separate path)

The root `Dockerfile` is a multi-stage Go build intended for source checkouts and is not
referenced by `deploy/docker-compose.yml`. It runs as non-root `mailgo` (UID/GID
`10001:10001`) and its image metadata exposes only 25/587/8080, while the process still
listens on the configured ports. Build and run it manually from the repository checkout
(adjust host paths, ports, and `.env` database host for container reachability). The example
assumes the `.env.example` data defaults `DATA_DIR=/data`, `MAILDIR_ROOT=/data/maildir`, and
`BACKUP_DIR=/data/backups`, and that you set the TLS paths in `.env` as in the Compose setup
above: `TLS_CERT_PATH=/etc/mailgo/tls/fullchain.pem` and
`TLS_KEY_PATH=/etc/mailgo/tls/privkey.pem`.

Prepare dedicated data and TLS-copy directories with UID/GID `10001:10001` permissions. Make
sure every parent path component down to `data/` and `certificates/` is traversable by GID
`10001` (for example a deployment directory owned `root:10001` with mode `0750`; grant only
the needed group traverse permission, never make certificates or the private key
world-readable). Copy the certificate chain and private key into this deployment's dedicated
`certificates/` directory as non-symlink copies—do not change the CA, system originals, or
their permissions. The `:ro` mount maps `certificates/fullchain.pem` / `certificates/privkey.pem`
to the two `.env` TLS paths:

```bash
docker build -f Dockerfile -t mailgo:source .
mkdir -p data/maildir data/backups data/spool certificates
sudo chown -R 10001:10001 data
# Dedicated TLS copies only (example source paths; replace with your renewed files).
sudo install -d -o root -g 10001 -m 0750 certificates
sudo install -o root -g 10001 -m 0640 /path/to/fullchain.pem certificates/fullchain.pem
sudo install -o root -g 10001 -m 0640 /path/to/privkey.pem certificates/privkey.pem
docker run -d --name mailgo --restart unless-stopped \
  --env-file deploy/.env \
  -p 25:25 -p 587:587 -p 143:143 -p 993:993 -p 127.0.0.1:18080:8080 \
  -v "$PWD/data:/data" \
  -v "$PWD/certificates:/etc/mailgo/tls:ro" \
  mailgo:source
```

`data/` and all of its subdirectories (`maildir`, `backups`, and the spool at
`/data/spool`) belong to `10001:10001` and match `DATA_DIR=/data`, `MAILDIR_ROOT=/data/maildir`,
and `BACKUP_DIR=/data/backups`. If you change those variables in `.env`, update the host data
subdirectories/mounts accordingly. `certificates/` is `root:10001` mode `0750` and only
`fullchain.pem`/`privkey.pem` are `root:10001` mode `0640`, so the container user can traverse
the directory and read the files via its primary GID `10001` without world-readable
permissions. After certificate renewal, copy the updated chain/key into these dedicated files
with the same ownership/modes and replace them atomically (write a temporary file in the same
directory and rename it into place). The directory mount makes the new files visible in the
running container; MailGO checks the files on new TLS handshakes and `/metrics` or alert
snapshot reads (at most once every 10 seconds) and picks them up without a restart, and keeps
the previous certificate if the replacement is invalid.

This source-built `docker run` path does not use Compose or `update.sh` version switching, and
`smoke-check.sh` is **not** applicable to it because that script relies on
`docker compose logs` and `current-release`. Verify the standalone container with the real
health endpoint and container logs instead:

```bash
curl -fsS http://127.0.0.1:18080/healthz   # expected body: ok
docker logs --since=5m mailgo
docker ps --filter name=mailgo
```

The versioned `update.sh` + `deploy/docker-compose.yml` workflow keeps using the prebuilt
release-binary path and `MAILGO_DIR="$PWD" sh ./smoke-check.sh` described above.

### 3. DNS and network requirements for real Internet mail

- Publish an `A`/`AAAA` record for `MAIL_HOSTNAME`, `MX` for each hosted mail domain pointing
  to that hostname, `SPF`, the admin-generated DKIM public key, and a DMARC policy.
- Configure a matching reverse DNS/PTR record for the sending IP and allow outbound TCP 25
  (and inbound TCP 25/587/143/993 or at least 993 if restricting IMAP) through the firewall.
- Obtain a publicly trusted TLS certificate whose SAN covers `MAIL_HOSTNAME`; a single
  certificate/key pair is used by both SMTP STARTTLS and IMAPS. For a private/intranet
  deployment, distribute your internal CA certificate to clients instead.
- Verify real inbound and outbound mail with a client you control after DNS propagates.
  Receiving/sending from arbitrary public providers depends on your DNS, IP reputation,
  firewall, and TLS setup and is outside automated CI (see the CI boundary section below).
- SMTP (25/587) and IMAP (143/993) apply per-source connection limits at TCP accept time:
  by default 20 concurrent connections and 60 new connections per minute, counted separately
  for SMTP and IMAP, with ports 25/587 sharing one bucket and 143/993 sharing another. IPv4
  uses the exact peer address, IPv4-mapped IPv6 is normalized to IPv4, IPv6 is aggregated per
  /64, and forwarded headers are ignored. Excess connections are rejected with SMTP `421` or
  IMAP `* BYE` (encrypted over TLS on 993), or closed directly if rejection workers are
  saturated. Limit state is pruned after an idle minute and hard-capped at 10,000 prefixes;
  while the table is full, unexpired idle entries still occupy slots and new prefixes are
  refused until pruning frees space. Tune or disable each limit with
  `SMTP_MAX_CONNECTIONS_PER_IP`, `SMTP_CONNECTIONS_PER_MINUTE`,
  `IMAP_MAX_CONNECTIONS_PER_IP`, and `IMAP_CONNECTIONS_PER_MINUTE` (`0` disables). Clients
  behind one NAT share a bucket, so raise the limits for busy offices or relays; see
  [docs/features-reference.md](features-reference.md#configuration).

### Inbound DMARC enforcement

MailGO evaluates SPF, DKIM, and DMARC for inbound SMTP `:25` mail and prepends an
`Authentication-Results` header to accepted messages. `DMARC_ENFORCE` defaults to `false`, which
keeps DMARC failures annotation-only. When set to `true`, MailGO returns a permanent SMTP `550`
response only when the envelope sender is non-empty, DMARC alignment fails, and the sender domain
publishes `p=reject`. Messages with an empty envelope sender (bounces/DSNs) are accepted, and
`p=quarantine` or `p=none` failures remain annotated and accepted. Authenticated submission on
`:587` is unaffected.

Recommended rollout: keep `DMARC_ENFORCE=false` until MX, SPF, DKIM, and DMARC DNS records are
verified and you have reviewed `Authentication-Results` on real inbound messages, then enable
enforcement and monitor logs.

### Inbound SMTP DNSBL

Set `SMTP_DNSBL_ZONES` to a comma-separated list of DNSBL zone domains (for example
`bl.example.test,bl2.example.test`) to reject inbound SMTP `:25` mail from listed direct client IPs.
The list is empty by default. Each transaction queries once at `MAIL FROM`, and a match returns a
permanent SMTP `550` naming the matched zone; submission on `:587` is never checked. IPv4 reverses
the octets, IPv6 reverses all 32 nibbles, IPv4-mapped IPv6 is normalized to IPv4, and loopback,
private, invalid, and non-unicast addresses are skipped. Queries use absolute names with a trailing
dot. NXDOMAIN means not listed; only trusted `127.0.0.0/8` answers outside the provider-error range
`127.255.255.0/24` count. Lookup errors and timeouts fail open, log the affected zone, and continue
to later zones within the finite 5-second total budget. Verify outbound DNS and the provider's terms, query
quota, and privacy policy before enabling, and never put secrets in zone names because logs and
`550` responses include the matched zone.

## Alternative: native binary with systemd

Run the same Linux binary directly when you do not want Compose:

1. Create a dedicated unprivileged user and directories (`/data/maildir`,
   `/data/backups`, `/data/spool`, `/etc/mailgo`) owned by that user. To bind SMTP port 25,
   submission 587, IMAP 143, IMAPS 993 and optionally HTTP 8080 directly as a non-root user,
   grant only `CAP_NET_BIND_SERVICE` via systemd `AmbientCapabilities` (shown below). If you
   instead choose unprivileged high ports (for example 2525/2587/10143/10993 and
   `127.0.0.1:8080`) or forward from a privileged proxy, you can omit that capability and set
   `HTTP_ADDR` to an unprivileged internal address.
2. Put the runtime variables from `deploy/.env.example` in `/etc/mailgo/mailgo.env` with mode
   `0600` and run the binary with that environment (for example
   `EnvironmentFile=/etc/mailgo/mailgo.env`). Paths such as `TLS_CERT_PATH`,
   `BACKUP_UPLOAD_COMMAND`, and `DATA_DIR` are host paths in this mode; adjust
   `ReadWritePaths` if your data directories are outside `/data`.
3. Example unit shape (copy and adjust user/paths/ports):
   ```ini
   [Unit]
   Description=MailGO
   After=network-online.target postgresql.service
   Wants=network-online.target

   [Service]
   User=mailgo
   Group=mailgo
   EnvironmentFile=/etc/mailgo/mailgo.env
   ExecStart=/usr/local/bin/mail-server
   # Required only when binding privileged ports (<1024) as non-root; omit for high ports.
   AmbientCapabilities=CAP_NET_BIND_SERVICE
   CapabilityBoundingSet=CAP_NET_BIND_SERVICE
   Restart=on-failure
   RestartSec=5
   NoNewPrivileges=true
   PrivateTmp=true
   ProtectSystem=strict
   ReadWritePaths=/data

   [Install]
   WantedBy=multi-user.target
   ```
   The binary must be executable by `mailgo` (for example installed at
   `/usr/local/bin/mail-server`), `/data` (or your configured paths) must be writable by that
   user, and `systemctl daemon-reload && systemctl enable --now mailgo` starts it. A TLS
   reverse proxy (Nginx, Caddy, OpenResty, etc.) should terminate HTTPS for Webmail and forward
   to `HTTP_ADDR`.

## Reverse proxy, admin access, and `/metrics`

- Keep `HTTP_ADDR` on loopback or a private network (`127.0.0.1:8080` in native mode; the
  bundled Compose maps to `127.0.0.1:18080` on the host) and terminate HTTPS at a reverse
  proxy. The proxy must set/overwrite `X-Real-IP`, `X-Forwarded-For`, and
  `X-Forwarded-Proto` rather than passing client-supplied values through. MailGO uses
  `X-Forwarded-Proto=https` to mark session cookies `Secure`; strip untrusted header values
  at the proxy.
- `TRUSTED_PROXY_CIDRS` must list only the exact reverse-proxy IP/CIDR that overwrites
  client headers. With it empty, forwarded IP headers are ignored and the TCP peer is used.
- `ADMIN_TOKEN` accepts comma-separated tokens for rotation. `ADMIN_ALLOW_IPS` restricts
  admin APIs and `GET /metrics` to configured client IPs/CIDRs (client IP comes from the
  trusted proxy only when `TRUSTED_PROXY_CIDRS` matches). Restrict admin access to a VPN/admin
  network or explicit allowlist; do not publish Webmail/admin plain HTTP to the Internet.
- `GET /healthz` is unauthenticated and returns `ok` for liveness. Prometheus
  `GET /metrics` uses the same admin authentication and IP/proxy rules; scrape it with
  `Authorization: Bearer <ADMIN_TOKEN>` over a protected management network. See the
  [feature reference](features-reference.md#operational-metrics-and-alerts) for metric names, thresholds, default-disabled alerts
  (`OPS_ALERTS_ENABLED=false`), cooldown/recovery semantics, and platform limits.
- Alert configuration semantics: `OPS_ALERTS_ENABLED` and `OPS_ALERT_BACKUP_FAILURE` are
  booleans (`true`/`false`; defaults `false`/`true`). Numeric threshold variables
  `OPS_ALERT_QUEUE_PENDING`, `OPS_ALERT_QUEUE_OLDEST`, `OPS_ALERT_DISK_FREE_PERCENT`, and
  `OPS_ALERT_CERT_DAYS` may each be set to `<=0` to disable that check (disk percent also
  rejects values `>100`; queue oldest accepts duration strings such as `30m`/`2h`).
  `OPS_ALERT_COOLDOWN` must be a strictly positive duration (default `1h`); `0s`, negative, or
  malformed values are rejected as invalid config, not treated as a disable switch.

## Backups, restore, and offline recovery

- The backup scheduler is controlled by `BACKUP_INTERVAL` / `BACKUP_KEEP` defaults and the
  admin Backup & Restore settings. Automatic and manual backups use the shared restore gate;
  archives contain Maildir files, core database rows, message flags, and a non-secret runtime
  configuration snapshot. External TLS/DKIM key files, `.env`, upload hook executable, and
  outbound queue/spool are **not** archived; back them up separately.
- Set `BACKUP_ENCRYPTION_KEY` in production and keep the key offline/separate. MailGO refuses to
  create new backups while no key is configured, so an upgrade stops manual and scheduled
  backups until the key is set; startup, existing archives, and restore keep working. Set
  `BACKUP_ALLOW_PLAINTEXT=true` only for an explicit, accepted plaintext fallback, because those
  archives contain password hashes and DKIM private keys in the clear. The admin Backup & Restore
  view reports the effective mode (`encrypted`, `plaintext`, or `blocked`). Verify each archive
  with the admin Verify action (or API) and periodically test restore into a clean target; restore
  reindexes only restored files and keeps legacy plaintext ZIP archives restorable, and encrypted
  archives are read with the key they were created with. Backup state sidecars (`.upload.json` and
  `.mailgo-backup-status.json`) are operational metadata, not backups.
- DKIM private keys are stored in PostgreSQL, so protect them at rest: give the database role only
  the privileges MailGO actually uses, restrict database and volume access to the MailGO process
  and its administrators, encrypt the database and backup volumes at the disk level, and treat the
  key as a signing credential that must be rotated after a suspected exposure.
- Offsite upload uses `BACKUP_UPLOAD_COMMAND` with a restricted environment and bounded
  timeout; use a separately installed helper script/binary, inspect upload state in the admin
  UI or `/metrics`, and never put credentials in the archive or command line.
- Bare-metal recovery from an encrypted archive (offline `backup-extract-config`, fresh
  PostgreSQL, archive restore) is documented step by step in
  [docs/features-reference.md](features-reference.md#bare-metal-recovery-from-an-encrypted-archive-linux-binary). After restoring,
  recreate `.env`, reapply `ADMIN_ALLOW_IPS`/proxy settings as needed, verify `/healthz`,
  check queue/backups/monitoring, and send a real test message.

## Upgrade and rollback with `update.sh`

On the versioned Docker deployment layout (see [docs/release.md](release.md) and
`deploy/update.sh`), `./update.sh` detects the host architecture with `uname -m`
(`x86_64`/`amd64` -> `amd64`, `aarch64`/`arm64` -> `arm64`; unsupported architectures fail
clearly), downloads the matching `mail-server-linux-$ARCH` release asset and `checksums.txt`,
verifies the exact asset line's SHA-256 and ELF header, caches the binary under
`releases/<tag>/mail-server-linux-$ARCH`, replaces the active binary atomically, rebuilds/starts
the existing Compose service, and runs health checks. The active path intentionally keeps the
legacy filename `mail-server-linux-amd64` because `deploy/Dockerfile.runtime` copies that name;
its contents match the host architecture (amd64 or arm64). `./update.sh vX.Y.Z` selects an
immutable version; `./update.sh status` shows local versions and the active binary SHA-256;
`./update.sh pre-tags` restores the one-time pre-versioning snapshot kept at the legacy path
`releases/pre-tags/mail-server-linux-amd64`. `MAILGO_AUTO_ROLLBACK=1` enables automatic rollback
when health checks fail, using the arch-specific cached binary for tagged releases or the legacy
`pre-tags` path. Existing amd64 cached releases (`releases/<tag>/mail-server-linux-amd64`) and
pre-tags snapshots remain compatible. Run the read-only smoke check from the deployment
directory with `MAILGO_DIR="$PWD" sh ./smoke-check.sh` (or pass `MAILGO_DIR=/path/to/deploy`)
after any deploy or rollback, and run `update.sh` from its own deployment directory or set
`MAILGO_DIR` explicitly. `update.sh` depends on `curl`, `python3`, `sha256sum`, `od`, GNU
`sort -V`, `sed`, `grep`, `tail`, `mktemp`, `mkdir`, `chmod`, `tr`, `uname`, and Docker Compose v2
(optional `GITHUB_TOKEN`); `smoke-check.sh` depends on `curl`, `docker`, `docker compose`,
`grep`, and `python3`. `update.sh` never overwrites an operator-managed production `docker-compose.yml`;
keep TLS mounts, network, and environment customization there.

For a release upgrade or rollback: confirm PostgreSQL schema changes are expand-only for
the target version, take/verify a backup before major changes, deploy the target tag, run
`MAILGO_DIR="$PWD" sh ./smoke-check.sh`, and fix forward with a new patch tag if needed. Never
rewrite an existing tag or release. New, registered, changed and reset passwords use Argon2id
PHC strings, and legacy hashes upgrade lazily on the first successful active login. v0.0.11
reads only the legacy three-part format, so once any account has a PHC hash, rolling back to
v0.0.11 (including automatic rollback) leaves that account unable to log in; roll back only
to a PHC-compatible version, or fix forward. Restoring a pre-upgrade backup discards later
changes.

Webmail sessions are stored in PostgreSQL for 7 days and survive process restarts;
existing in-memory sessions require one login after upgrading to this release, and
expired, revoked, or inactive-account session rows are pruned at startup and every 6
hours. If PostgreSQL is unavailable, Webmail authentication is rejected instead of
falling back to process memory. Rolling back to an older binary without persistent
sessions is schema-compatible but returns to in-memory sessions, so users must log in
again.

## Continuous integration boundary

The GitHub Actions `build` job and tag release job cross-compile both `linux/amd64` and
`linux/arm64` static binaries with matching `checksums.txt`; Gitea Actions cross-compiles both
as well. GitHub Actions `test` runs unit/race/PostgreSQL-gated tests plus a real-service loopback E2E
step (within the protected `test` job after the serial PostgreSQL-gated step, with a bounded
step timeout) before `build` can run. That E2E step builds the native Go binary, creates a
fresh isolated `mailgo_e2e_*` database in the job's PostgreSQL 17 service, starts MailGO only
on `127.0.0.1` high ports with a temporary test CA/SAN certificate, creates temporary users
only under an RFC 2606 `.example` domain, and exercises bootstrap/admin/user/session flows,
SMTP submission STARTTLS with Chinese subject/body and a >=2 MiB binary attachment (SHA-256),
IMAPS certificate/hostname verification, fetch/move/`\Deleted` EXPUNGE, Webmail API
send/download, queue drain with zero failed/unfinished jobs, and Maildir/index consistency.
It refuses non-CI/ambient production env and never sends external mail or uses real channels.

CI does **not** test public DNS propagation, real MX/SPF/DKIM/DMARC lookups, outbound
Internet port 25, public CA issuance, production reverse proxies/firewalls, external
notification providers, or third-party desktop/mobile clients. Validate those on a staging
or production host with your real domain and clients before relying on mail delivery.

## Production readiness checklist

- [ ] Public DNS (MX/SPF/DKIM/DMARC/PTR) and firewall/port 25 routing verified externally.
- [ ] If `DMARC_ENFORCE=true`, `p=reject` failures, `p=quarantine`/`p=none`, and empty-sender
      bounce traffic were tested against the real domain.
- [ ] If `SMTP_DNSBL_ZONES` is set, outbound DNS, the provider's terms/query quota, a known-listed
      test IP, and fail-open behavior on lookup failure were verified.
- [ ] TLS certificate/key mounted read-only or installed on host with correct permissions,
      matching `MAIL_HOSTNAME`; renewal is picked up by new connections without a restart
      (atomic replacement and a directory mount for containers; checks run on handshakes and
      `/metrics` or alert reads at most once every 10 seconds).
- [ ] PostgreSQL 17 is persistent, backed up, isolated with a dedicated user, strong
      credentials, and TLS/private network; connection pool/load is sized for one MailGO
      instance using local Maildir storage.
- [ ] `.env` is mode `0600`, excluded from Git, and contains fresh unique `ADMIN_TOKEN`
      (no placeholder/example values); bootstrap credentials removed after first login.
- [ ] `ADMIN_ALLOW_IPS` restricted and `TRUSTED_PROXY_CIDRS` set only to the overwriting
      reverse proxy; Webmail/admin HTTP is behind HTTPS and not exposed publicly in plaintext.
- [ ] Persistent volumes for Maildir, backups, and spool are mounted with correct ownership
      and enough free space; disk usage/queue/certificate metrics are monitored.
- [ ] `BACKUP_ENCRYPTION_KEY` stored offline and separate from the archives; backup schedule and
      retention verified; at least one manual backup, verify, and restore drill completed; offsite
      upload state/alerting tested if enabled.
- [ ] PostgreSQL access restricted to the MailGO process and its administrators, the database and
      backup volumes encrypted at the disk level, and DKIM private keys rotated after any suspected
      exposure.
- [ ] Monitoring scrapes `GET /metrics` with admin auth; optionally enable
      `OPS_ALERTS_ENABLED=true`, configure an enabled notification channel, and verify
      thresholds/cooldown/recovery behavior without exposing secrets in messages.
- [ ] Real inbound/outbound mail and common clients (Webmail, IMAP, SMTP submission) tested
      end to end, including STARTTLS/IMAPS certificate trust and Chinese/attachment handling.
