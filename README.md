# MailGO

English (canonical) · [中文部署指南](docs/zh-CN/deployment.md) · [Deployment guide](docs/deployment.md) · [Detailed reference](docs/features-reference.md)

MailGO is a self-hosted mail server in one static Go binary. It combines SMTP inbound and authenticated submission, IMAP4rev1, DKIM/SPF/DMARC verification, a PostgreSQL-backed outbound queue, scheduled Maildir backups, and an embedded Webmail and admin console.

## Why MailGo

- **Single process to run**: one Linux binary serves SMTP, submission, IMAP, Webmail/admin API, backup scheduling, and outbound delivery. The PostgreSQL driver is pure Go, and the embedded UI needs no Node build step.
- **Built-in Webmail**: a browser-ready mailbox and admin console are embedded in the binary, which reduces the number of services to install and keep updated.
- **Connection-flood protection**: SMTP (25/587) and IMAP (143/993) enforce per-source limits by default of 20 concurrent connections and 60 new connections per minute per protocol, with IPv4-mapped IPv6 normalized and IPv6 aggregated per /64; each limit is tunable or can be disabled. Clients behind one NAT share a bucket, limit state is capped at 10,000 prefixes, and saturated rejection workers close excess connections directly. See [configuration](docs/features-reference.md#configuration).
- **Opt-in DMARC enforcement**: inbound SMTP annotates SPF/DKIM/DMARC results by default. Setting `DMARC_ENFORCE=true` rejects only non-empty envelope senders whose DMARC alignment fails under `p=reject`, while `p=quarantine`, `p=none`, and bounce/DSN messages with an empty envelope sender remain accepted and annotated. See [configuration](docs/features-reference.md#configuration) and [inbound DMARC enforcement](docs/deployment.md#inbound-dmarc-enforcement).
- **Opt-in inbound DNSBL rejection**: setting `SMTP_DNSBL_ZONES` (empty by default) queries the direct inbound `:25` client IP once per transaction against the configured zones. IPv4 and IPv6 (reversed nibble) lookups skip loopback, private, invalid, and non-unicast addresses, reject only trusted `127.0.0.0/8` answers outside `127.255.255.0/24` with a permanent `550` naming the matched zone, treat NXDOMAIN as unlisted, and fail open with a log line on errors or timeouts. Verify outbound DNS and the provider's terms, query quota, and privacy policy before enabling, and never include secrets in zone names because logs and `550` responses include the matched zone. See [configuration](docs/features-reference.md#configuration) and [inbound SMTP DNSBL](docs/deployment.md#inbound-smtp-dnsbl).
- **Careful backup and restore**: Maildir plus core PostgreSQL data are archived, encrypted by default unless plaintext is explicitly allowed, verified, restored with reindexing, and can support offline recovery. See [docs/features-reference.md](docs/features-reference.md#backups-and-restore) and [docs/deployment.md](docs/deployment.md#backups-restore-and-offline-recovery).
- **PostgreSQL is required**: accounts, domains, message metadata, settings, the outbound queue, and hashed 7-day Webmail sessions live in PostgreSQL 17, while message bodies stay in local Maildir.
- **Source available, not OSI open source**: MailGO uses the [MIT + No Capture License (MITNC-1.1)](LICENSE), which is not OSI-approved. Read it before redistribution or production use.

### How it differs

| Project | Deployment | Included features |
|---|---|---|
| MailGO | Go static binary | SMTP and authenticated submission, IMAP, Webmail/admin API, PostgreSQL-backed outbound queue, scheduled Maildir backups, DKIM/SPF/DMARC verification |
| [mailcow](https://mailcow.email/) | Docker-based suite | Mail server/groupware built around Postfix, Dovecot, Rspamd, SOGo and related components |
| [Stalwart](https://stalw.art/docs/install/) | Single Rust binary, script or container | Mail and collaboration with SMTP, IMAP, JMAP, CalDAV, CardDAV, WebDAV |
| [maddy](https://maddy.email/) | Go daemon | SMTP, IMAP storage, DKIM/SPF/DMARC |

## Quick start

The bundled deployment runs a release binary through Docker Compose. It does not start PostgreSQL
or expose its database port. Provision PostgreSQL 17 privately and separately.

Prerequisites include Linux x86_64/amd64 or aarch64/arm64, Docker Engine with Compose v2, and a private PostgreSQL 17 server reachable from the `mail` container. Public traffic also needs DNS (MX, SPF, DKIM, DMARC, PTR) and outbound/inbound port 25. Terminate HTTP TLS at a reverse proxy. SMTP and IMAP TLS use certificate and key files from a dedicated read-only directory; MailGO checks them on new handshakes and on `/metrics` or alert reads (at most once every 10 seconds), so atomically replaced renewals are served on new connections without a restart.

For a new deployment, create the example environment only when `deploy/.env` does not already exist:

```bash
if [ ! -e deploy/.env ]; then cp deploy/.env.example deploy/.env; fi
chmod 600 deploy/.env
```

Edit `deploy/.env` to set `DATABASE_URL` (reachable from inside the container), `MAIL_HOSTNAME`, and other settings from [deploy/.env.example](deploy/.env.example). Before first use, set a strong `ADMIN_TOKEN` and a `BACKUP_ENCRYPTION_KEY` (at least 16 bytes, kept offline): without it, new backups are refused unless `BACKUP_ALLOW_PLAINTEXT=true` is set explicitly. For a new empty database, optionally set `BOOTSTRAP_ADMIN_EMAIL` and `BOOTSTRAP_ADMIN_PASSWORD`, then remove both after first login. See [docs/deployment.md](docs/deployment.md#1-prepare-the-host-and-files) and the [production readiness checklist](docs/deployment.md#production-readiness-checklist).

For example, release `v0.0.11` publishes only `mail-server-linux-amd64` and `checksums.txt` and has
no arm64 asset. From `deploy/`, `./update.sh v0.0.11` downloads the matching amd64 asset, verifies
it, starts the Compose service, and avoids a separate manual `docker compose up` step. Check the
assets for the tag you choose. On arm64, use a version that publishes
`mail-server-linux-arm64`, or build from source with the root `Dockerfile` path in
[docs/deployment.md](docs/deployment.md#building-from-source-with-the-root-dockerfile-separate-path).
That source path does not use the later Compose release-binary workflow.

```bash
cd deploy
./update.sh v0.0.11
curl -fsS http://127.0.0.1:18080/healthz
# Expected body: ok
MAILGO_DIR="$PWD" sh ./smoke-check.sh
```

Use the HTTPS reverse proxy or a local SSH tunnel to reach Webmail. Do not expose the plain HTTP
endpoint publicly. Full host, DNS, TLS, PostgreSQL, reverse-proxy, systemd, and production-readiness
steps are in [docs/deployment.md](docs/deployment.md). Update and rollback workflows are in
[docs/release.md](docs/release.md).

## Project map

- **Deployment guide**: [docs/deployment.md](docs/deployment.md) and the [Chinese beginner supplement](docs/zh-CN/deployment.md).
- **Detailed reference**: [docs/features-reference.md](docs/features-reference.md) for architecture, feature behavior, configuration, API, metrics, backup/restore, and bare-metal recovery. Use [docs/deployment.md](docs/deployment.md) for the supported/unsupported capability matrix.
- **Release and rollback**: [docs/release.md](docs/release.md) for the maintainer release chain, server layout, and rollback procedure.
- **Releases**: [GitHub Releases](https://github.com/z1HwanG/MailGo/releases) and [CHANGELOG.md](CHANGELOG.md). Use the exact release page for asset availability.
- **Contributing and security**: [CONTRIBUTING.md](CONTRIBUTING.md) and [SECURITY.md](SECURITY.md).
