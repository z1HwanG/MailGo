## Summary
<!-- Briefly explain what this PR changes and why. -->

Closes #

## Type and Risk
- [ ] Standard feature or fix (low risk)
- [ ] Protocol change (SMTP / IMAP; label `risk:protocol`)
- [ ] Database schema change (label `risk:db`; complete the checklist below)

## Database Expand-Contract Checklist (complete only when `risk:db` is selected)
- [ ] This release contains expand-only compatible changes (new tables, nullable columns, or columns with defaults), and the previous binary still works with the new schema
- [ ] No column is dropped or renamed in the same release; destructive cleanup is deferred to a later release
- Rollback considerations:

## Local Static Checks (L1; no local preview server or browser debugging)
- [ ] `gofmt -l .` produces no output
- [ ] `go vet ./...` passes
- [ ] `go test -count=1 ./...` passes
- [ ] `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build ./cmd/server` and `CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build ./cmd/server` pass and the output binaries are removed
- [ ] `git diff --check` passes

Node.js is not required for local L1. If Node.js is available locally, `node --check internal/webapi/static/app.js` and `node internal/webapi/tests/app.test.js` may be run as optional extra checks; the GitHub Actions `test` job is the authoritative runner for both Node checks.

## Changelog
- [ ] User-visible changes are recorded under `[Unreleased]` in `CHANGELOG.md`
- [ ] Internal or documentation-only change with no changelog entry required (explain):

## Workflow Hygiene
- [ ] Public content contains no deployment fingerprints (placeholders only; exact server, mirror, and runner details stay in local private notes)
- [ ] This is the only active open PR (submit one, verify one, merge one)

## Post-Deployment Verification
<!-- List the endpoints, ports, or UI behavior that require special verification after deployment to production. -->
