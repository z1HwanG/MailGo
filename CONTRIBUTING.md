# Contributing to MailGO

## Before You Start

- Read `AGENTS.md` for the full branch, CI, release, and security workflow.
- When inspection, testing, review, or implementation uncovers an actionable problem, open a GitHub Issue immediately in English and describe the observed behavior, expected result, evidence, and risks.
- All project documentation and GitHub Issue/PR content are English by default. Chinese documentation is allowed only as an explicitly supplemental translation linked from the canonical English source.

## Branches and Pull Requests

- `main` is the only long-lived branch; do not create a permanent `dev` branch.
- Use short-lived branches such as `feat/<issue>-<desc>`, `fix/<issue>-<desc>`, `refactor/<desc>`, `chore/<desc>`, or `docs/<desc>`.
- Pull requests are Squash Merged on GitHub only after explicit maintainer confirmation. Include `Closes #<issue>` in the PR body and fill in the PR template.
- Keep each PR focused on one concern and small enough to review safely.

## Local Checks

Run the L1 static checks before pushing. Do not start local preview servers or headless browsers for validation.

- `gofmt -l .` (output must be empty)
- `go vet ./...`
- `go test -count=1 ./...`
- `node --check internal/webapi/static/app.js`
- `node internal/webapi/tests/app.test.js`
- `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build ./cmd/server` (remove the resulting binary after verification)
- `git diff --check`

GitHub Actions runs the Go suite with the race detector (`go test -race -count=1 ./...`), while Gitea Actions runs the non-race suite with `-count=1` and cross-compiles the Linux amd64 binary. Both workflows run `node --check internal/webapi/static/app.js`; the standalone Node regression (`node internal/webapi/tests/app.test.js`) is a local L1 check and is not currently run by either CI workflow.

## Changelog

Add user-visible changes under `## [Unreleased]` in `CHANGELOG.md`. The release job reads the tag's matching changelog section for GitHub Release notes.

## Releases and Deployment

Agents stop after opening a CI-green PR and wait for explicit confirmation before merging. Merge confirmation authorizes only Squash Merge, Gitea `main` synchronization, and L3 checks. Publishing a release and deploying to production require a separate explicit confirmation after one or more PRs are merged. A combined "merge and release" or "merge and deploy" instruction authorizes both chains in one go. Release confirmation covers release-prep changelog work, the immutable tag, GitHub Release, production deployment, and smoke verification without another prompt.

## Security

Do not report vulnerabilities in public issues. Follow `SECURITY.md` for private reporting.
