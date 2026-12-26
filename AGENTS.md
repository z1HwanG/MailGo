# MailGO Agent Instructions

## Project Overview

MailGO is a self-hosted mail server written in Go (SMTP 25/587, IMAP 143/993, DKIM signing, SPF/DKIM/DMARC verification, scheduled Maildir backups) with an embedded Webmail UI (`internal/webapi/static/`, no Node build step). PostgreSQL stores accounts and message metadata; Maildir files store message bodies; outbound mail goes through a PostgreSQL spool queue.

## Local Checks

Run static checks only — do not start a local web preview server or open headless browsers for local UI debugging (user preference).

- `go test ./...`
- `go vet ./...`
- `node --check internal/webapi/static/app.js`
- Linux cross-compile check: `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build ./cmd/server` (do not leave untracked binaries in the repo).

## Dual Remotes (GitHub + Gitea)

Push every shipped change to **both** remotes on `main` (do not rely on a one-click script; run the git and SSH commands explicitly):

- `origin` -> `https://github.com/z1HwanG/MailGO.git` (`https://github.com/z1HwanG/MailGo`)
- `gitea` -> `https://git.z1hwang.cn/Zeehow/MailGo.git`

Git on this Windows machine uses global proxy `http://127.0.0.1:7897`. If direct DNS/proxy routing to Gitea misbehaves, bypass proxy per command with:

```powershell
git -c http.proxy= -c https.proxy= push gitea main
```

Gitea HTTPS push works through 1Panel OpenResty WAF (`1pwaf`): `defaultUrlBlack.json` rule `000001` had `git|` removed on the server (so `*.git/...` URLs are not blocked), and `urlWhite.json` has whitelist rules for `*.git/info/refs`, `git-upload-pack`/`git-receive-pack`, and `/api/v1/repos/.../contents/`. Do not re-enable a bare `\.git` blacklist rule for Gitea. SSH to the server via alias `1panel` (`ssh.z1hwang.cn`); if local DNS fails for `z1hwang.cn`, connect with `ssh -o HostName=85.189.55.35 1panel ...`.

## CI Workflows (GitHub Actions + Gitea Actions)

Keep both workflow files in their respective directories — GitHub reads `.github/workflows/`, Gitea reads `.gitea/workflows/`:

- **GitHub Actions** — `.github/workflows/build.yml`:
  - `runs-on: ubuntu-latest`.
  - Runs `go test ./...`, cross-compiles `mail-server-linux-amd64`, uploads an artifact, and refreshes GitHub Release tag `latest` (the production `update.sh` downloads this exact release binary).
- **Gitea Actions** — `.gitea/workflows/build.yml`:
  - Job `build` **must use `runs-on: stoke-2cpu`** (the user's self-hosted runner label).
  - That runner is a `hostexecutor` runner (`stoke`, v13.2.2-stoke.2): no Docker step isolation, user `runner` (in `docker` group), with `git`, `curl`, `node` v22 preinstalled, **but Go is not preinstalled in `PATH`** and outbound HTTPS to `dl.google.com` works.
  - The workflow checks out via `git init` + `git fetch --depth 1 https://git.z1hwang.cn/<repo>.git <sha>` (avoids needing `actions/checkout` from github.com), installs/caches Go `1.26.0` under `$HOME/.cache/mailgo-toolchain/`, then runs `go test ./...`, `go vet ./...`, and builds `mail-server-linux-amd64`.

## Release & Deployment Chain (Manual Steps)

For every completed feature/fix the user asks to ship:

1. Local static checks only: `go test ./...`, `go vet ./...`, `node --check internal/webapi/static/app.js`. Do **not** start a local preview server or browser debugging.
2. Commit and push `main` to GitHub: `git push origin main`.
3. Push `main` to Gitea: `git -c http.proxy= -c https.proxy= push gitea main` (or plain `git push gitea main` when proxy routes correctly).
4. Wait for GitHub Actions `build` for the pushed commit SHA to complete with `success` (it publishes the `latest` release binary). Also verify Gitea Actions run for that commit succeeds on `stoke-2cpu`.
5. Deploy on `1panel` over SSH:
   `ssh 1panel "/opt/1panel/apps/mailgo/mailgo/update.sh"`
6. Verify over SSH: container status, recent `docker compose logs --tail`, and `curl -s http://127.0.0.1:18080/healthz` (expect `ok`). If only docs/CI changed and server code is unchanged, deployment can be skipped after Actions pass.
