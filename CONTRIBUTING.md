# Contributing to MailGO

## Before You Start

- Read `AGENTS.md` for the full branch, CI, release, and security workflow.
- When inspection, testing, review, or implementation uncovers an actionable problem, open a GitHub Issue immediately in English and describe the observed behavior, expected result, evidence, and risks.
- All project documentation and GitHub Issue/PR content are English by default. Chinese documentation is allowed only as an explicitly supplemental translation linked from the canonical English source.

## Branches and Pull Requests

- `main` is the only long-lived branch; do not create a permanent `dev` branch.
- Use short-lived branches such as `feat/<issue>-<desc>`, `fix/<issue>-<desc>`, `refactor/<desc>`, `chore/<desc>`, or `docs/<desc>`.
- Pull requests are Squash Merged on GitHub. Include `Closes #<issue>` in the PR body and fill in the PR template.
- Keep each PR focused on one concern and small enough to review safely.

## Local Checks

Run the L1 static checks before pushing. Do not start local preview servers or headless browsers for validation.

- `gofmt -l .` (output must be empty)
- `go vet ./...`
- `go test ./...`
- `node --check internal/webapi/static/app.js`
- `git diff --check`

## Changelog

Add user-visible changes under `## [Unreleased]` in `CHANGELOG.md`. The release job reads the tag's matching changelog section for GitHub Release notes.

## Releases and Deployment

Tagging, publishing a GitHub Release, and deploying to production require explicit user confirmation. The fixing PR may be merged and verified before that confirmation, but work must stop at a release-ready commit.

## Security

Do not report vulnerabilities in public issues. Follow `SECURITY.md` for private reporting.
