# MailGO Agent Instructions

## Project Overview

MailGO is a self-hosted mail server written in Go (SMTP 25/587, IMAP 143/993, DKIM signing, SPF/DKIM/DMARC verification, scheduled Maildir backups) with an embedded Webmail UI (`internal/webapi/static/`, no Node build step). PostgreSQL stores accounts and message metadata; Maildir files store message bodies; outbound mail goes through a PostgreSQL spool queue.

## Local Checks

Run static checks only — do not start a local web preview server or open headless browsers for local UI debugging (user preference).

- `go test ./...`
- `go vet ./...`
- `node --check internal/webapi/static/app.js`
- Linux cross-compile check: `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build ./cmd/server` (do not leave untracked binaries in the repo).

## Saved Release & Deployment Workflow

Every completed feature/fix that the user asks to ship follows this exact chain:

1. Verify locally with `go test ./...` and `node --check internal/webapi/static/app.js`.
2. Commit and push to `main` on GitHub (`origin` -> `https://github.com/z1HwanG/MailGo`).
3. Wait for GitHub Actions workflow `build` for the pushed commit SHA to reach `conclusion=success` (query GitHub API; it publishes the `latest` release binary `mail-server-linux-amd64`).
4. Deploy on the production server over SSH alias `1panel` by running `/opt/1panel/apps/mailgo/mailgo/update.sh`.
5. Verify container status, recent `docker compose logs --tail` and `http://127.0.0.1:18080/healthz` over SSH.

### One-command script

From PowerShell in the repo root:

```powershell
# Test + commit + push + wait for Actions + deploy to 1panel + health check
.\scripts\release.ps1 -Message "Describe your change"

# Only test + commit + push + wait for GitHub Actions build, without deploying
.\scripts\release.ps1 -Message "Describe your change" -SkipDeploy
```

Notes:
- `scripts/release.ps1` commits with `git add -A` only when changes exist. Keep unrelated untracked files out of the repo before running it.
- Set `$env:GITHUB_TOKEN` if GitHub API rate limits cause polling errors on a public repo.
- Server update script location and default health URL: `MAILGO_DIR=/opt/1panel/apps/mailgo/mailgo`, `MAILGO_HEALTH_URL=http://127.0.0.1:18080/healthz`.
