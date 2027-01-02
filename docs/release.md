# Release and Deployment Guide

This guide is the canonical English reference for MailGO's release/deployment chain, server layout, `update.sh` behavior, and rollback procedure. Policy rules, permissions, and the L1/L2/L3 quality gates remain in [AGENTS.md](../AGENTS.md); contributor workflow guidance is in [CONTRIBUTING.md](../CONTRIBUTING.md). For operator setup, see [docs/deployment.md](deployment.md) and the supplemental [Chinese deployment guide](zh-CN/deployment.md).

The release chain is intentionally manual; there is no one-click release script.

## Normal feature release

1. Open a GitHub Issue, add it to the target milestone (for example `v0.0.2`), and apply labels (`feat`/`fix`, plus `risk:db` or `risk:protocol` when applicable).
2. Branch from `main` and verify locally (L1):

   ```bash
   git switch main && git pull origin main
   git switch -c feat/42-short-desc
   # ... edit ...
   gofmt -l .
   go vet ./...
   go test -count=1 ./...
   CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build ./cmd/server
   CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build ./cmd/server
   git diff --check
   ```

   Remove the generated build binaries; do not leave untracked binaries in the repository, and do not start a local server or browser preview for validation.
3. Commit and push the topic branch to GitHub, then open a PR using `.github/pull_request_template.md` with `Closes #<issue>` in the body:

   ```bash
   git push -u origin feat/42-short-desc
   ```

4. Wait for GitHub `test` and `build` to pass. Do **not** merge. Report the PR URL, CI result, target version, and release impact, then request explicit user confirmation to merge.
5. After the user explicitly confirms the merge, Squash Merge the PR on GitHub; the topic branch is auto-deleted. Sync `main` to Gitea and confirm L3: both GitHub `main` and Gitea `main` must be green for the same merge SHA.

   ```bash
   git switch main && git pull origin main && git push gitea main
   ```

   Confirm the Gitea Actions run for this SHA succeeds on the Gitea runner. Do not create a tag, GitHub Release, or deployment yet. Only after this L3 pass may the next issue/branch/PR begin (WIP=1).
6. Stop and request a separate explicit confirmation to publish and deploy the next release. If the user already gave a combined instruction such as `merge and release` or `merge and deploy`, continue without asking again.
7. After release confirmation, finalize `CHANGELOG.md` as described in the [Changelog Policy](../AGENTS.md#changelog-policy), complete the [pre-release documentation audit](../AGENTS.md#pre-release-documentation-audit), and create and merge the release-prep PR under that confirmation. After every release-prep PR is merged, sync the resulting `main` to Gitea and confirm L3 for the new SHA (both GitHub `main` and Gitea `main` must be green) before creating or pushing a tag:

   ```bash
   git switch main && git pull origin main && git push gitea main
   ```

   Do not tag until this L3 check succeeds for the final `main` SHA.
8. Create and push the immutable release tag only after the L3 check in step 7 passes (`-` suffix such as `-rc.1` creates a GitHub prerelease):

   ```bash
   git tag -a v0.0.2 -m "Release v0.0.2"
   git push origin v0.0.2
   git push gitea v0.0.2
   ```

9. Wait for the GitHub Actions `build` job and tag-triggered `release` job to succeed; the release job publishes the immutable GitHub Release with `mail-server-linux-amd64`, `mail-server-linux-arm64`, and `checksums.txt`.
10. Without asking again after release confirmation, deploy that specific version on the production server (run explicitly over SSH), unless the user explicitly requested merge-only or no deployment. Replace `<prod>` and `<app-dir>` with the real SSH alias and app directory before running, and keep the quotes to prevent shell redirection:

   ```bash
   ssh '<prod>' "'<app-dir>/update.sh' v0.0.2"
   ssh '<prod>' "sh '<app-dir>/smoke-check.sh'"
   ```

11. Run a real end-to-end check: send and receive one test email and confirm it lands in Inbox / Sent and the outbound queue drains.

## Dual-remote synchronization

`origin` is the GitHub source of truth and the only place for Issues, milestones, labels, PRs, and Releases. `gitea` is the private mirror and runner. The normal flow syncs only merged `main` to Gitea; never open separate PRs on Gitea (GitHub PRs do not trigger Gitea `pull_request` runs). The optional L2 pre-check exception for pushing a topic branch to Gitea on demand is defined in [AGENTS.md](../AGENTS.md#ci-workflows--three-quality-gates); delete such a branch after the check. Keep manual pushes enabled instead of periodic mirror pulls so Gitea Action triggers stay predictable. Create and push tags only after explicit release confirmation and the L3 check required by step 7.

Sync merged `main` to Gitea after merging on GitHub:

```powershell
git switch main
git pull origin main
git push gitea main
# or, if a local proxy interferes with the private mirror:
git -c http.proxy= -c https.proxy= push gitea main
```

Gitea HTTPS push goes through the server's reverse-proxy WAF. Its URL blacklist must not block Git smart HTTP endpoints (`*.git/info/refs`, `*.git/git-upload-pack`, `*.git/git-receive-pack`). Keep server-specific WAF rules, host IPs, and paths in local private notes rather than in this public repository.

SSH to the production server via the alias recorded in local private notes (written as `<prod>` below); if local DNS for the server domain fails, resolve the host IP through DoH and pass it with `ssh -o HostName='<resolved-ip>' '<prod>' ...`. Replace `<resolved-ip>` and `<prod>` with real values before running, and keep the quotes to prevent shell redirection.

## Server layout and `update.sh` behavior

- Production app directory on the server is written as `<app-dir>` below; the exact path lives in local private notes.
- Multi-version storage:
  - `releases/<tag>/mail-server-linux-$ARCH` + `checksums.txt`: cached verified downloads for the host architecture (`x86_64`/`amd64` -> `amd64`, `aarch64`/`arm64` -> `arm64`; keeps the last 5 tags by default via `MAILGO_KEEP_RELEASES`, always keeping the active and previous tag).
  - `current-release`: text file recording the currently active tag.
  - `mail-server-linux-amd64`: legacy active filename atomically replaced for `Dockerfile.runtime` compatibility (`deploy/Dockerfile.runtime` copies that name); its binary content matches the host architecture (`amd64` or `arm64`). The server's `docker-compose.yml` contains server-specific configuration (panel network, cert volume, env vars) and is **never** overwritten by `update.sh`.
  - `releases/pre-tags/mail-server-linux-amd64`: automatic one-time backup of the pre-versioning binary on the first new-script run (legacy snapshot filename on every host architecture, with `checksums.txt` computed over that filename).
- `./update.sh` detects the host architecture via `uname -m` (fails clearly for unsupported architectures), downloads and verifies the matching `mail-server-linux-$ARCH` release asset from `checksums.txt` using the exact asset name, and caches it under `releases/<tag>/mail-server-linux-$ARCH`. Existing amd64 caches (`releases/<tag>/mail-server-linux-amd64`) and pre-tags snapshots stay compatible.
- `./update.sh` with no arguments queries the GitHub `/releases/latest` API, which automatically returns the latest **stable** release and skips `-rc` prereleases.
- `./update.sh vX.Y.Z` deploys a specific tag. `./update.sh status` shows the current and local versions and still prints the active binary SHA-256.
- `MAILGO_AUTO_ROLLBACK=1` is off by default. After deployment, `update.sh` polls `/healthz` up to 25 times with 2-second intervals and a 5-second timeout per request. If health checks fail and auto-rollback is enabled, it redeploys the previous release only when the previous tag differs from the target and its cached binary is available (the arch-specific cached binary for tagged releases or the legacy `pre-tags` snapshot); otherwise it reports an error that automatic rollback is unavailable and exits nonzero. It disables the auto-rollback flag during the rollback to avoid a rollback loop. Without auto-rollback, it prints the manual rollback command and exits nonzero.

For operator-facing deployment layout, dependency, and smoke-check details, see [docs/deployment.md](deployment.md#upgrade-and-rollback-with-updatesh).

## Rollback procedure

1. Check whether the problematic version changed the database schema (`risk:db`) and whether it can read Argon2id PHC password hashes. Expand-only schema changes remain safe for binary rollback, but schema compatibility alone is not sufficient: v0.0.11 reads only the legacy three-part password hash format. Once any account has been created, registered, reset, changed, or lazily upgraded to PHC, rolling back to v0.0.11 leaves those accounts unable to log in. Rolling back to a binary that predates PostgreSQL Webmail sessions is schema-compatible, but it returns to in-memory sessions and users must log in again; the `web_sessions` table is ignored. Before any manual rollback, `MAILGO_AUTO_ROLLBACK=1`, or `pre-tags` restore, confirm the target binary can read PHC hashes; prefer a PHC-compatible version or fix forward. Restoring a pre-upgrade backup also discards changes made after that backup. Replace `<prod>`, `<app-dir>`, and `vX.Y.Z` with real values and a PHC-compatible target version before running, and keep the quotes to prevent shell redirection:

   ```bash
   ssh '<prod>' "'<app-dir>/update.sh' vX.Y.Z"
   ```

   Use `./update.sh status` to list local versions under `releases/`. To restore the pre-versioning binary snapshot taken before the first tagged release, run:

   ```bash
   ssh '<prod>' "'<app-dir>/update.sh' pre-tags"
   ```

   Confirm that the `pre-tags` snapshot can read PHC hashes before using it.

2. Re-run `smoke-check.sh` on the server (`ssh '<prod>' "sh '<app-dir>/smoke-check.sh'"`).
3. Fix forward on `main` (or a `hotfix/*` branch from the last good tag, then merged back into `main`) and release a new patch version `vX.Y.(Z+1)` — never overwrite an old tag or release.
