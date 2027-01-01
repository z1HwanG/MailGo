# Contributing to MailGO

## Before You Start

- Read [AGENTS.md](AGENTS.md) for branch, CI, and security rules, and [docs/release.md](docs/release.md) for detailed release/deployment and rollback operations.
- When inspection, testing, review, or implementation uncovers an actionable problem, open a GitHub Issue immediately in English and describe the observed behavior, expected result, evidence, and risks.
- All project documentation and GitHub Issue/PR content are English by default. Chinese documentation is allowed only as an explicitly supplemental translation linked from the canonical English source.

## Branches and Pull Requests

- `main` is the only long-lived branch; do not create a permanent `dev` branch.
- Use short-lived branches such as `feat/<issue>-<desc>`, `fix/<issue>-<desc>`, `refactor/<desc>`, `chore/<desc>`, or `docs/<desc>`.
- Pull requests are Squash Merged on GitHub only after explicit maintainer confirmation. Include `Closes #<issue>` in the PR body and fill in the PR template.
- **WIP=1:** keep at most one active topic branch / open PR at a time — submit one, verify one, merge one. Do not open the next branch or PR until the current PR is merged or closed, `main` is synced to the private mirror, and L3 is green. Multiple open Issues are fine as backlog.
- **Dependabot PRs:** Dependabot is limited to one open PR per ecosystem, but multiple ecosystems can still open PRs at once. `.github/workflows/dependabot-wip.yml` runs daily and on manual dispatch to keep only the oldest open Dependabot-authored PR; it comments on and closes newer Dependabot PRs with branch deletion (English comment explaining WIP=1 and the deferral) and never touches human-authored PRs.
- Keep each PR focused on one concern and small enough to review safely.
- Public Issues, PR bodies, comments, templates, docs, and commit messages must not contain deployment fingerprints (server host/IP, SSH alias, production app directory, panel/WAF product names, private mirror URL/account, runner label/version/user, local proxy ports). Use placeholders such as `<prod>`, `<app-dir>`, and `<private-mirror-url>`; exact values live only in local private notes.

## Local Checks

Run the L1 static checks before pushing. Do not start local preview servers or headless browsers for validation.

- `gofmt -l .` (output must be empty)
- `go vet ./...`
- `go test -count=1 ./...`
- `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build ./cmd/server` and `CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build ./cmd/server` (remove the resulting binaries after verification)
- `git diff --check`

Node.js is not required for local L1. When Node.js is available locally, `node --check internal/webapi/static/app.js` and `node internal/webapi/tests/app.test.js` may be run as optional extra checks.

GitHub Actions runs the Go suite with the race detector (`go test -race -count=1 ./...`), while Gitea Actions runs the non-race suite with `-count=1` and cross-compiles the Linux amd64 and arm64 binaries. GitHub Actions `test` is the authoritative runner for both Node checks (`node --check internal/webapi/static/app.js` and `node internal/webapi/tests/app.test.js`); the Gitea workflow does not run Node.

## Docker Base Image Digests

`Dockerfile` and `deploy/Dockerfile.runtime` keep the official base image tags and pin each
`FROM` line to the multi-architecture index digest for `linux/amd64` and `linux/arm64`. To
refresh a pin, inspect the official tag, verify both platforms are listed in the index, and
replace the `@sha256:...` suffix in every matching `FROM` line:

```bash
docker buildx imagetools inspect golang:1.26-alpine
docker buildx imagetools inspect alpine:3.21
```

Use the top-level `Digest` value from each index, update both `alpine:3.21` pins together, and
rebuild both Dockerfiles to verify the change. The `linux/amd64` and `linux/arm64` entries must
remain present in the inspected index.

## Changelog

Add user-visible changes under `## [Unreleased]` in `CHANGELOG.md`. The release job reads the tag's matching changelog section for GitHub Release notes.

## Releases and Deployment

Agents stop after opening a CI-green PR and wait for explicit confirmation before merging. Merge confirmation authorizes only Squash Merge, Gitea `main` synchronization, and L3 checks. Publishing a release and deploying to production require a separate explicit confirmation after one or more PRs are merged. A combined "merge and release" or "merge and deploy" instruction authorizes both chains in one go. Release confirmation covers release-prep changelog work, the mandatory pre-release audit and update of all project documentation, the immutable tag, GitHub Release, production deployment, and smoke verification without another prompt.

The detailed release/deployment chain, server layout, `update.sh` behavior, and rollback procedure are documented in [docs/release.md](docs/release.md).

Before a release is tagged, the release-prep PR must audit and update all project documentation so it matches the release at the tagged commit: `README.md`, `docs/release.md`, `docs/deployment.md`, `docs/zh-CN/deployment.md`, deployment examples under `deploy/`, and `CONTRIBUTING.md` / `AGENTS.md` whenever workflow, configuration, or commands changed.

## Security

Do not report vulnerabilities in public issues. Follow `SECURITY.md` for private reporting.
