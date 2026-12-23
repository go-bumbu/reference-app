# Features — what exists, what is partial, what is deliberately missing

Status of every capability, and where it lives. Check here before adding one: the gap may be deliberate, or
already catalogued with a direction in the project's task tracker (galdr, project REFAPP). Layering and decisions:
[architecture.md](architecture.md).

## Status

| Feature | Status | Where |
|---|---|---|
| CLI: `start`, `version` | Implemented | `app/cmd/root.go`, `app/cmd/server.go` — cobra |
| Layered config (defaults → `.env` → file → `REFAPP_*` env) | Implemented | `app/cmd/config.go` — [server-lifecycle.md](server-lifecycle.md) |
| Structured logging | Implemented | `app/logger` — console handler on a TTY, JSON otherwise |
| Main HTTP server + graceful shutdown | Implemented | `app/cmd/serve.go` |
| Observability server (`/metrics`, `/health`, `/ready`) | Implemented, opt-in | `app/router/observability.go`; `Observability.Enabled` |
| Real health / readiness checks | Partial | both probes answer a static `OK`; wire real state when startup work appears |
| Background jobs: queue, workers, cron schedules, per-run logs and progress | Implemented | `internal/jobs` on `go-bumbu/tempo` (tables `tempo_tasks`, `tempo_schedules`; logs in `Jobs.LogDir`); started last in `runServer`, stopped in the shutdown hook |
| Job `scan-notes`: walks every note of the tenant | Implemented, stub work | `internal/jobs/scannotes.go`; `scanNoteStub` waits 50 ms per note in place of real work; logs one line per scanned note, so the log endpoint (at most 1000 lines) shows only the last ones of a large tenant |
| Jobs per tenant: runs, logs, schedules visible to their tenant only; one waiting or running run per tenant and job | Implemented | the tenant id rides in tempo's params; `/jobs`, `/job-runs` — [api.md](api.md) |
| Jobs admin / ops view across tenants | Not implemented | no admin role; every job API is tenant-scoped |
| Run history per tenant | Partial | `HistorySize` is shared by every tenant: a busy tenant pushes out the others' old runs and their logs |
| Cron dates a month lacks (30 February, 31 April, 29 February of a year that is not a leap year) | Implemented, in tempo | `schedule.ValidateCron` (tempo v0.4.4 or later), which `validateCron` calls, refuses with a `422` a cron that names only such dates, or 29 February only with a year field that takes no leap year, and a number out of its field's range in a list of any field (month 0 in `0,1`, minute 60 in `0,60`). tempo's scheduler skips a day a month lacks: `0 0 0 31 * ?` fires on the 31st only |
| Missed schedule fires replayed after a restart | Not implemented, by tempo's design | a fire due while the server was down is skipped |
| Jobs across several server processes | Not implemented | one process per database and log directory: tempo's queue and scheduler hold within one process |
| Request logging, panic recovery, Prometheus request metrics | Implemented | `go-bumbu/http/middleware` wrapping the whole router in `router.New`; metrics only with `Observability.Enabled`, labelled by gorilla route template (`reportRoute`), `unmatched` for 404/405 |
| REST API `/api/v0`: `info`, `me`, notes list / create / get / update / delete | Implemented | `app/router/api_v0.go` — [api.md](api.md) |
| Tags: one tree per tenant, any number per note, notes listed by tag (subtree included) | Implemented | `internal/notes/tags.go`, `tagstore.go` (closure table via `go-bumbu/closure-tree`); `/tags`, `/notes/{id}/tags/{tagId}`, `GET /notes?tag=` |
| Tag groups (several trees, codex's media) and tag facets / counts | Not implemented, by design | one tree of tags for notes; the sidebar is a plain tree, no per-tag counts |
| Notes list pagination | Not implemented | `List` returns the whole tenant in one page; the UI's search filters on the client |
| RFC 9457 problem+json errors, masked in production | Implemented | `go-bumbu/http/problemjson`; `Env.Production` |
| Request ids, unmasked problem log | Implemented | `withRequestID` (`app/router/requestid.go`): `req-id` in the request log = problem `reference` = `Request-Id` response header; `logProblem` logs every problem in full |
| Client ip behind a reverse proxy | Implemented | `Server.TrustedProxies` → `middleware.ClientIPFromXFF`; empty logs the direct peer |
| OpenAPI contract tests + spectral lint | Implemented | `app/router/openapi_test.go`, `make spec-lint` |
| Go API client | Implemented | `libs/client` |
| SQLite (default) / Postgres persistence | Implemented | `github.com/go-bumbu/db/gormdb` — [database.md](database.md) |
| Versioned schema migrations | Not implemented | each module `AutoMigrate`s its own tables at startup |
| Multi-tenancy, just-in-time tenant + user provisioning | Implemented | `internal/tenants`, auth guard — [auth-and-tenancy.md](auth-and-tenancy.md) |
| Auth `none` (fixed `admin` of `default`) | Implemented | demos and local development only |
| Auth `proxy` (trusted reverse-proxy headers) | Implemented | `app/router/auth.go` via `go-bumbu/userauth/headerauth` |
| API keys: user-created, scoped `<area>:read`/`write`, on a key-only mount `/api/key/v0` | Implemented, `proxy` mode only | `libs/keyscope`, `app/router/keyauth.go`, `handlers/apikeys.go`, keys in `go-bumbu/userauth`'s `pat` (table `user_pats`) — [auth-and-tenancy.md](auth-and-tenancy.md); only `notes` is open to keys, tags / jobs / key management are closed |
| API keys in `none` mode, per-action scopes, keys owned by a tenant or a service account | Not implemented, by design | keys need a real user behind the proxy; scopes are one read/write level per area |
| API keys from a browser on another origin (CORS) | Not implemented | no CORS or preflight handling; a script, the Go client or a browser extension with host permissions is unaffected |
| Web UI settings: API keys | Implemented | `webui/src/views/settings/ApiKeysView.vue`, `components/apikeys/`, after codex's: list, create (token shown once), revoke; hidden when the server offers no keys |
| Auth `oidc` | Not implemented | reserved: config accepts it, `router.New` refuses it, so `start` fails |
| Login forms, passwords, sessions | DIY by design | delegated to the reverse proxy / identity provider |
| Tenant / user administration API | Not implemented | tenants and users only appear through provisioning |
| Roles or per-user permissions inside a tenant | Not implemented | every user of a tenant reads and writes all its notes, by design of the prototype |
| Vue web UI, embedded in the binary | Implemented | `webui/`, `app/spa` — [web-ui.md](web-ui.md) |
| Web UI search (notes, client-side `?q=` filter) | Implemented | `webui/src/App.vue`, `views/NotesView.vue` |
| Web UI settings: theme, light / dark / auto mode | Implemented, per device | `webui/src/views/settings/`; kept in `localStorage`, no user settings API |
| Web UI settings: Jobs | Implemented | `webui/src/views/settings/JobsView.vue`, `components/jobs/`, after aether's Tasks page: run now with progress, schedules, runs with cancel and log |
| Web UI tags: sidebar tree, drag a note onto a tag, tag editor dialog | Implemented | `webui/src/components/AppNav.vue`, `components/tags/` — [web-ui.md](web-ui.md); nothing about tags lives in the settings |
| Moving tags without a pointer drag | Partial | "Move to…" in the editor nests a tag anywhere (keyboard, touch); reordering among siblings is drag only |
| More than 1000 tags per tenant | Not implemented, by design | `notes.MaxTagsPerTenant` keeps `GET /tags` one unpaginated response |
| A 422 listing every failing field | Not implemented | `notes.ValidationError` holds one field; the spec says the server stops at the first |
| Case-insensitive tag names, a unique constraint on sibling names | Not implemented | names are unique among siblings as written; the check runs in the transaction, not as a constraint (Postgres can race two renames) |
| Build metadata (`version`, `GET /info`) | Implemented | `app/metainfo`, set by goreleaser `-ldflags` |
| Release: zips, debs, container image, UI zip | Implemented | goreleaser — [releasing.md](releasing.md) |
| Tool versions pinned in one place, shared by local make and CI | Implemented | `Makefile` vars (`make tools` → checksum-checked `bin/`), `tools/go.mod` via `go tool -modfile`, `webui/.nvmrc` — [DEVELOPMENT.md](../../DEVELOPMENT.md) → "Tools", [testing.md](testing.md) |
| CI calling the same make targets as local verify | Implemented | `.github/workflows/ci.yml`: one PR job running `make tools`, `make ui-prepare`, `make verify`, then `make secrets-range BASE=HEAD^1` on the PR's merge commit; golangci-lint issues as inline PR annotations (`.github/golangci-lint-matcher.json`). It restores the Go and golangci-lint caches that the `cache` job of `.github/workflows/weekly.yml` saves on `main` (weekly and after a Go dependency bump, from a `make verify` run), and saves none — [testing.md](testing.md) → "CI vs local" |
| Fast local gate: tidy `go.mod`s, lint, tests with `-race`, the web UI's lint, format check, type check and tests | Implemented | `make check` (`CHECK_TARGETS`, the gates of `verify` minus the slow ones, with `ui-test` where `verify` runs `ui-coverage`), run by hand — [testing.md](testing.md) |
| Git hooks (a pre-commit check) | Not implemented | Removed on purpose: commits run with no check. `make check` by hand and `make verify` in CI cover it |
| Repo hygiene gates: tidy `go.mod`s, shellcheck, spelling | Implemented | `make tidy-check`, `make lint-sh`, `make spell` (`_typos.toml`), all in `verify` — [testing.md](testing.md) |
| GitHub workflow checks: syntax, `run:` shell, Actions security (SHA-pinned action `uses:`, no untagged or `:latest` image (a tag passes, no digest needed), no checkout that does not set `persist-credentials` (an explicit `true` passes), no workflow-level write permissions that a job of a multi-job workflow inherits, no cache in a release) | Implemented | `make lint-actions` (in `verify`): actionlint (`tools/go.mod`) with the pinned shellcheck, zizmor (pinned binary) with `--offline` on `.github/workflows` — [testing.md](testing.md) |
| Secret scanning: the working tree, untracked files included, and every commit of a PR | Implemented | gitleaks (`tools/go.mod`): `make secrets` (`gitleaks dir`, in `verify`) with `.gitleaks-worktree.toml` (extends `.gitleaks.toml`; allowlist of the gitignored build, dependency and local data paths only), `make secrets-range BASE=<sha>` (`gitleaks git --remerge-diff`) with the strict `.gitleaks.toml` (default rules, no allowlist, so a file forced in with `git add -f` is scanned), run by `ci.yml` with `BASE=HEAD^1`, the first parent of the PR's merge commit, on a `fetch-depth: 0` checkout — [testing.md](testing.md). The binary, not gitleaks-action, which needs a paid license for an organisation; no allowlist for test files |
| Known vulnerabilities in reachable code (modules and the standard library) | Implemented | `make vuln`: `govulncheck ./...` (`tools/go.mod`) on the Go of the `toolchain` line of `go.mod`, or of its `go` line without one, once per platform the release ships (`VULN_PLATFORMS`: linux/amd64, linux/arm64, windows/amd64, darwin/amd64, darwin/arm64), run weekly, on demand and after a Go dependency bump on `main` by the `vuln` job of `.github/workflows/weekly.yml` (`contents: read`; a failure is reported by GitHub's default notification, no issue is opened) and by `make tag` before it changes any tag — [testing.md](testing.md), [releasing.md](releasing.md). Not in `verify`, by design: the database changes over time, so the same commit could pass today and fail tomorrow; no skip switch in `make tag` |
| Go formatting gate: `gofumpt`, `gci` import groups | Implemented | `formatters:` in `.golangci.yaml`, checked by `make lint` (in `verify`), fixed by `make fmt` — [testing.md](testing.md) → "Lint" |
| Go correctness linters: error wrapping, nil returns, unclosed bodies and rows, missing contexts, unchecked type assertions, non-exhaustive enum switches | Implemented | `errorlint`, `nilerr`, `nilnil`, `bodyclose`, `noctx`, `contextcheck`, `rowserrcheck`, `sqlclosecheck`, `forcetypeassert`, `exhaustive` in `.golangci.yaml`, run by `make lint` (in `verify`) — [testing.md](testing.md) → "Lint" |
| Go idiom and modern Go linters: likely bugs, golint rules, newer stdlib forms, needless conversions and parameters, error naming | Implemented | `gocritic` (default + `diagnostic`), `revive` (default rules), `modernize`, `intrange`, `perfsprint`, `usestdlibvars`, `unconvert`, `unparam`, `errname` in `.golangci.yaml`, run by `make lint` (in `verify`) — [testing.md](testing.md) → "Lint" |
| Go test linters: subtests that call `t.Parallel()` inconsistently, test helpers without `t.Helper()` | Implemented | `tparallel` and `thelper` in `.golangci.yaml`, run by `make lint` (in `verify`) — [testing.md](testing.md) → "Lint". The test bodies passed to `forEachDB` are excluded from `thelper` by one `exclusions.rules` entry, since `t.Helper()` there would report every failure at the `forEachDB` line instead of the failing check; `testifylint` is off, nothing imports testify |
| Go docs linters: doc comments on every package and exported name, ending in a period; common misspellings | Implemented | `revive` rules `exported` and `package-comments` (whole module, `internal/` included), `godot` (default scope: doc comments only), `misspell` in `.golangci.yaml`, run by `make lint` (in `verify`) — [testing.md](testing.md) → "Lint" |
| Coverage gate: per package and total, with exclusions | Implemented | `make coverage`: `go-test-coverage` (`tools/go.mod`) with `.testcoverage.yml` — 70% per package, 85% total over `internal/` and `libs/`, `app/` and `main.go` excluded — [testing.md](testing.md) |
| Web UI gates: ESLint, Prettier check, type check, coverage floor | Implemented | `make ui-lint` (`webui/eslint.config.js`, `--max-warnings 0`), `make ui-fmt-check`, `make ui-type-check`, `make ui-coverage` (thresholds in `webui/vitest.config.ts`), all in `verify` — [testing.md](testing.md) |
| One license policy for Go modules and npm packages | Implemented | `make license-check` (in `verify`): go-licence-detector and `webui/scripts/license-check.mjs` both read `zarf/allowedLicenses.json`; npm-only overrides in its `npmOverrides` — [testing.md](testing.md) → "License check" |
| Third-party license notices shipped with the UI (`THIRD_PARTY_LICENSES.txt`) | Not implemented | by decision: the Go side ships no notices either, so the UI does not get them alone |
| Known vulnerabilities in the web UI's npm dependencies | Implemented | `make ui-audit`: `npm audit --omit=dev --audit-level=high`, run weekly and on demand by the `ui-audit` job of `.github/workflows/weekly.yml` and by `make tag`; not in `verify`, for the reason `vuln` is not — [testing.md](testing.md) |
| docker compose setup | Not implemented | planned in the project's task tracker (galdr, project REFAPP) |
| Layer rules enforced in lint | Implemented | two `depguard` rules in `.golangci.yaml` (`internal/` and `libs/` never import `app/` or `internal/`), run by `make lint` (in `verify`); `.go-deps-view.config` visualizes the tiers — [architecture.md](architecture.md) → "Layering" |
