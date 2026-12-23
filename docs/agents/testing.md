# Testing — gates, test layers, conventions

How to verify a change before calling it done, and what each test layer protects.
See [architecture.md](architecture.md) for the tiers the layers follow.

## Gates

| Target | What it runs |
|---|---|
| `make test` | `go test ./... -race -shuffle=$(TEST_SHUFFLE)` — the fast suite, SQLite only; writes the cover profile `coverage.out` |
| `make test-alldbs` | `go test ./... -race -shuffle=$(TEST_SHUFFLE) -cover` with `TESTDBS_ALL=1`: module tests on Postgres too (needs docker) |
| `make coverage` | the coverage gate: `go-test-coverage` with `.testcoverage.yml` on `coverage.out`; runs no tests, so run `make test` first |
| `make lint` | `golangci-lint run` with the pinned release binary `bin/golangci-lint-$(GOLANGCI_LINT_VERSION)`, downloaded and checksum-checked on first use (`make tools`); none needed on `PATH`. It checks formatting too: a file the formatters of `.golangci.yaml` would change fails it |
| `make fmt` | `golangci-lint fmt` with the same binary: rewrites the Go files with the formatters (`gofumpt`, `gci`), the fix for a formatting failure of `make lint`; not a gate and not in `verify` |
| `make lint-sh` | shellcheck on every committed `*.sh` (`git ls-files '*.sh'`: today `zarf/packaging/*.sh`) with the pinned release binary `bin/shellcheck-$(SHELLCHECK_VERSION)` (`make tools`). The shell of workflow `run:` blocks is checked by `make lint-actions`, and Makefile recipes are not checked |
| `make lint-actions` | the GitHub workflows of `.github/workflows`: actionlint (pinned in `tools/go.mod`) checks their syntax and expressions, and the shell of `run:` blocks with the pinned `bin/shellcheck-$(SHELLCHECK_VERSION)` (`-shellcheck`; `-pyflakes=` turns pyflakes off), so nothing on `PATH` changes the result. zizmor, the pinned release binary `bin/zizmor-$(ZIZMOR_VERSION)` (`make tools`), audits them for security issues with `--offline` (no GitHub API call): every action `uses:` pinned to a full commit SHA, no image (`docker://` in `uses:`, the image of `container:` or `services:`) with no tag or the `:latest` tag (any other tag, such as `alpine:3.20`, passes, so no image has to be pinned to a digest; none are used today), no checkout that does not set `persist-credentials` (an explicit `true` passes), no setup-go or setup-node cache in `release.yml`, and, in a workflow with more than one job, no workflow-level write permissions that a job inherits because it sets no `permissions:` of its own. It does not check the version comment after each SHA, nor that `persist-credentials` is `false`, nor workflow-level write permissions that every job overrides or that the one job of a workflow inherits: those are conventions that reviewers check. Fix a finding; do not silence it. Both run, then the target fails if either found an issue |
| `make spell` | typos with the pinned release binary `bin/typos-$(TYPOS_VERSION)` (`make tools`) on every file git does not ignore, dotfiles included: docs, comments, strings and identifiers. `_typos.toml` holds the exclusions (`go.sum`, `webui/package-lock.json`, `**/testdata/fuzz/**`) and the allowed words: add a false positive there with a comment, fix a real typo |
| `make secrets` | gitleaks (pinned in `tools/go.mod`) on the working tree, `gitleaks dir .` with `.gitleaks-worktree.toml`: it extends `.gitleaks.toml` (the default rules) with an allowlist of the gitignored build, tool, dependency, coverage and local data paths only, mirroring `.gitignore` (`bin`, `webui/node_modules`, `webui/dist`, `dist`, `app/spa/files/ui`, `zarf/appData/{session,sqlite,job-logs}`, `data`, `carbon.db`, every `testdbs_sqlite` dir, `coverage.out`, `cover.out`, `cover.html`, `webui/coverage`). Every other file is scanned, untracked ones included, so a new file fails before it is committed. `--redact` keeps a found secret out of the output. No allowlist for test files: make a test key at runtime, and mark a literal that cannot be avoided with a `gitleaks:allow` comment on its line |
| `make secrets-range` | gitleaks on the commits `BASE..HEAD` (`gitleaks git --log-opts`) with the strict `.gitleaks.toml`: the default rules and no allowlist, so a gitignored file that `git add -f` forces into a commit is scanned too: `make secrets-range BASE=<commit>`. CI runs it with `BASE=HEAD^1`, the first parent of the PR's merge commit (the tip of the branch the PR merges into), so the range is the PR's commits plus the merge commit and a secret added and removed again inside a branch fails too. `--remerge-diff` (git 2.36+) scans a merge commit's change against git's automatic merge, so a secret added while resolving a conflict fails as well. Not in `verify`, which has no base to compare with; a `BASE` that is not a local commit fails |
| `make vuln` | govulncheck (pinned in `tools/go.mod`) on `./...`: fails on a known vulnerability of the Go vulnerability database that the code reaches through its call graph, in a module or in the standard library of the Go of the `toolchain` line of `go.mod`; one in a package the code never calls is only counted. It scans once per platform the release ships, `VULN_PLATFORMS` (linux/amd64, linux/arm64, windows/amd64, darwin/amd64, darwin/arm64; keep it in sync with the builds of both `.goreleaser*.yaml` files), with `GOOS`, `GOARCH` and `CGO_ENABLED=0` set as the release builds, since a file, a dependency or a vulnerability can be limited to one platform; every platform is scanned, then the target fails naming each one that failed. It reads the `toolchain` line with `go mod edit -json`, takes that toolchain's `GOROOT` (`go env GOROOT` with `GOTOOLCHAIN` set to the line; the go command downloads it when it is not the local one) and puts its `bin/` first on `PATH` with `GOTOOLCHAIN=local` and `GOROOT` set to that root (a `GOROOT` exported by your shell would load the standard library of another Go and fail every scan), so it scans the Go CI and `release.yml` build with, whatever Go is installed; govulncheck prints that Go (`-show version`) before each scan. govulncheck itself is built once for the host (`go tool -n govulncheck` prints its path): `GOOS` set for `go tool` would build a binary the host cannot run. A `go.mod` without a `toolchain` line scans `go<go line>` instead, the Go setup-go installs then when the line has a patch number: `go mod tidy` drops a `toolchain` line equal to the `go` line (one left there makes govulncheck fail with "updates to go.mod needed"), so the line goes away when the `go` line rises to the patched release. A `go` line without a patch number, such as `1.26`, scans its first release, `go1.26.0`: `go1.26` names a language version, not a toolchain the go command can download. setup-go takes the newest 1.26.x for it instead (cached on the runner, else downloaded), so CI and the scan then run different Go. A `go.mod` with neither line fails instead of scanning the local Go. Needs the network. Not in `verify`: the database changes over time, so the same commit can pass today and fail tomorrow. `.github/workflows/weekly.yml` runs it weekly, on demand and after a Go dependency bump on `main`, and `make tag` runs it after `verify`, before it changes any tag ([releasing.md](releasing.md)). Fix a finding by upgrading the module to its fixed version, or a standard library one by raising the `toolchain` line (`go mod edit -toolchain=go1.x.y`), the one edit that moves CI, the release and `make vuln` together |
| `make spec-lint` | spectral on `docs/openapi/api-v0.yaml` with `.spectral.yaml`, failing on warnings |
| `make ui-lint` | ESLint in `webui/` with `webui/eslint.config.js`: the recommended rules of ESLint, typescript-eslint and eslint-plugin-vue, then eslint-config-prettier, which turns off every rule Prettier owns; `--max-warnings 0`, so a warning fails it too |
| `make ui-fmt-check` | `prettier --check` on `webui/src`, `webui/scripts` and the config files, with `webui/.prettierrc.json`; `make -C webui fmt` fixes a failure |
| `make ui-type-check` | `vue-tsc --noEmit` in `webui/`, the sources, the specs and `webui/scripts/*.ts` |
| `make ui-test` | `vitest run` in `webui/`: the specs of `src/__tests__/` and `scripts/`. In `check`; `verify` runs `ui-coverage` instead |
| `make ui-coverage` | `vitest run --coverage` in `webui/` (`@vitest/coverage-v8`): runs the specs and fails below the thresholds of `webui/vitest.config.ts`; the HTML report goes to the gitignored `webui/coverage/` |
| `make ui-audit` | `npm audit --omit=dev --audit-level=high` in `webui/`: fails on a high or critical advisory for a package the UI ships. Not in `verify`, for the reason `vuln` is not: `weekly.yml` runs it weekly and on demand, and `make tag` runs it after `vuln` |
| `make ui-build` | `npm run build` in `webui/`: the production build, into the gitignored `webui/dist`; it leaves the embedded UI (`app/spa/files/ui`) alone and does not reinstall `node_modules`, so run `make ui-prepare` first. `make package-ui` (the release build) is not part of `verify` |
| `make mod-verify` | `go mod download` + `go mod verify`: fails when a downloaded module does not match `go.sum` (download first, since `go mod verify` skips modules not in the cache) |
| `make tidy-check` | `go mod tidy -diff` for the main module and `go -C tools mod tidy -diff` for `tools/go.mod`: prints the diff and fails when either `go.mod`/`go.sum` pair is not tidy; changes nothing. Fix with `go mod tidy` or `go -C tools mod tidy`, never `-modfile=tools/go.mod` |
| `make go-floor-check` | fails when the `go` line of `go.mod` (`go mod edit -json`) is above `GO_FLOOR` (1.26.0), compared with `sort -V`: `go get` raises it silently and every consumer inherits it; raise `GO_FLOOR` on purpose. It also fails when `go.mod` has no `go` line: the empty version would sort below `GO_FLOOR` and pass. It does not check `tools/go.mod`: keep that `go` line at or below the one of `go.mod`, and give it no `toolchain` line, so the tools run on the Go CI installs, the `toolchain` line of `go.mod`. It does not read the `toolchain` line of `go.mod` either: that line is the Go CI and the release build with, not a floor for consumers (Go ignores it outside this module), and `go mod tidy` keeps it unless it equals the `go` line |
| `make check` | the fast gates `CHECK_TARGETS`: `tidy-check` + `lint` + `test` (with `-race`) + `ui-lint` + `ui-fmt-check` + `ui-type-check` + `ui-test`; runs every one, then fails if any failed. The UI gates read `webui/node_modules`, so run `make ui-prepare` once first. No `fmt` step: `lint` fails on unformatted code, and `make fmt` fixes it. You run it by hand; no git hook runs it |
| `make verify` | every gate, `VERIFY_TARGETS`: `mod-verify` + `go-floor-check` + `tidy-check` + `lint` + `test` + `license-check` + `lint-sh` + `lint-actions` + `spell` + `secrets` + `coverage` + `spec-lint` + `ui-lint` + `ui-fmt-check` + `ui-type-check` + `ui-coverage` + `ui-build`; runs every check, then fails if any failed. It does not call `check`, so the tests run once: `coverage` comes after `test`, whose profile it reads, and `ui-coverage` runs the UI specs in place of `ui-test`. Benchmarks, fuzzing, `vuln` and `ui-audit` are not part of it, run `make benchmark` / `make fuzz` / `make vuln` / `make ui-audit` |
| `make fuzz` | every fuzz target (`go test -list '^Fuzz' ./...`) for `FUZZTIME` (10s) each; random, so not a gate and not in `verify` |

**Before calling work done run `make verify`, plus `make test-alldbs` when a store or migration changed.**
`verify` does not stop at the first failure: it runs every check and reports all failures in one run.

- **Race detector and shuffled order**: both test targets run with `-race` (it needs cgo: `CGO_ENABLED=1` and a C
  compiler) and `-shuffle=$(TEST_SHUFFLE)`. `TEST_SHUFFLE` defaults to the fixed seed `1`, so every run uses the same
  order and an order-dependent test fails every time, not by chance. Run `TEST_SHUFFLE=on make test` to try a random
  order; a failing package prints its seed as `-test.shuffle N`, and `TEST_SHUFFLE=N make test` replays that order.
- **Coverage gate**: `go-test-coverage`, pinned in `tools/go.mod`, with the thresholds and exclusions of the
  committed `.testcoverage.yml`: every package under `internal/` and `libs/` must reach **70%** on its own, and
  `internal/` plus `libs/` together **85%**. `app/` and `main.go` are excluded, from the total too: `app/` is covered
  by the router and process tests, which the per-package profile credits to the test's own package (so
  `app/router/handlers` shows 0%). It reads the profile `make test` wrote, so `verify` runs the suite once; a
  package without tests is in the profile at 0% and fails. On a failure it lists the packages below the threshold and
  the uncovered lines per file. If a package falls below, write the missing tests — never lower a threshold or
  exclude the package. To try another config, point `COVERAGE_CONFIG` at a copy:
  `make coverage COVERAGE_CONFIG=/tmp/testcoverage.yml`.
- **UI coverage gate**: `make ui-coverage` with the `coverage.thresholds` of `webui/vitest.config.ts`, a floor for
  the whole UI (statements 85, branches 85, functions 80, lines 85: the coverage of 2026-12-09, rounded down to a
  multiple of 5). It covers `webui/src` and `webui/scripts`, minus the specs, `test-setup.ts`, `main.ts`, `env.d.ts`
  and the `license-check.mjs` entry point. Raise a threshold as coverage grows; never lower one to make a change
  pass.
- **UI lint**: turn an ESLint rule off only with a comment in `webui/eslint.config.js` saying why it is wrong here,
  never because the current code breaks it.
- **License check**: one policy, `zarf/allowedLicenses.json`, for both ecosystems; `make license-check` runs both
  halves, then fails if either found a license off the list. The Go half is `go-licence-detector`, indirect
  dependencies included; it reads `allowlist` and `maybelist`. The npm half is `webui/scripts/license-check.mjs`
  (license-checker-rseidelsohn) on the production tree of `webui/` (`dependencies`, not `devDependencies`); it reads
  `webui/node_modules`, so run `make ui-prepare` first. It accepts an SPDX expression when it evaluates to allowed
  (`OR`: any branch, `AND`: every part, `WITH`: the license id decides), and never a missing, `UNKNOWN`, `UNLICENSED`
  or guessed (`*`) license. A package whose metadata is wrong but whose real license is fine gets an entry in
  `npmOverrides`, keyed `<name>@<version>`, with `checked` saying where the real license was confirmed;
  go-licence-detector ignores that key. `webui/scripts/licenses.spec.ts` covers the policy. A new dependency with a
  license outside the list fails; ask before widening the list. The detector and `go-test-coverage`
  are pinned in `tools/go.mod`, a separate module, and run through `go tool -modfile=tools/go.mod`, so nothing needs
  installing and the main `go.mod` gets no tool dependencies. Change them with
  `go -C tools get -tool <module>@<version>`, never with `-modfile` from the root. A tool version whose `go` line is
  above the one of `go.mod` raises the `go` line of `tools/go.mod`: pick an older version instead (`go-test-coverage`
  stays at v2.19.0, the last on Go 1.26).
- **Lint**: `standard` linters plus `nolintlint`, `gocyclo` (15), `gocognit` (15), `nestif` (6) and `gosec`; complexity
  linters are skipped in `_test.go`. The correctness linters run on tests too: `errorlint`, `nilerr`, `nilnil`,
  `bodyclose`, `noctx`, `contextcheck`, `rowserrcheck`, `sqlclosecheck`, `forcetypeassert` and `exhaustive` (a switch
  over an enum lists every value, even with a trailing fallback: there is no `default-signifies-exhaustive`, so a new
  value fails lint at every switch that misses it). The idiom and modern Go linters run on tests too: `gocritic` (its
  default checks plus the `diagnostic` tag; not `performance` or `style`), `revive` (its default rules), `modernize`
  (the code Go 1.26 writes shorter: `new(expr)`, `errors.AsType`, `WaitGroup.Go`, range over an int), `intrange`,
  `perfsprint`, `usestdlibvars`, `unconvert`, `unparam` and `errname` (error types end in `Error`, sentinels start with
  `Err`). The test linters: `tparallel` flags `t.Parallel()` called in only some subtests of a test, or only in the
  parent; `thelper` wants a helper that takes `*testing.T` to call `t.Helper()` first. One `exclusions.rules` entry
  spares the test bodies passed to `forEachDB` (matched by their `forEachDB(t, func(t *testing.T, db *gorm.DB) {` line):
  they are tests, and `t.Helper()` in them would report every failure at the `forEachDB` line. The docs linters:
  `revive`'s default rules `exported` and `package-comments` want a doc comment on every package and every exported name
  in the module, `internal/` included (a module's exported names are its API); `godot` wants doc comments (its default
  scope, `declarations`: not inline comments) to end in a period; `misspell` flags common English misspellings. A doc
  comment is a sentence that starts with the name and says what it does. Initialisms are upper case (`BindIP`,
  `attachAPIV0`); a config field keeps its old key with a `config:"..."` tag. The architecture linter: `depguard` fails
  an import that breaks a layer (a file under `internal/` or `libs/` importing `app/` or `internal/`); the rules, and
  what to change when a module grows subpackages, are in [architecture.md](architecture.md) → "Layering". A `//nolint`
  must name the linter and explain itself — fix the code instead when you can. The `formatters:` of `.golangci.yaml` are
  part of the same run: `gofumpt` (a stricter `gofmt`) and `gci` with the import groups standard library, third party,
  then this module (`localmodule`, read from `go.mod`, so a copied project needs no rename). A formatting issue fails
  `make lint`; run `make fmt` to fix it (`golangci-lint fmt --diff` shows the change first). No `goimports`: as a check
  it adds nothing over `gci`, since the compiler already rejects unused or missing imports. The list of a failing run is
  complete: `issues.max-same-issues` and `issues.max-issues-per-linter` are `0` (no limit), and `issues.uniq-by-line`
  is `false`. The defaults hide all but 3 issues with the same text (every formatter issue has the same text), and all
  but one issue per line (a blank import of a sibling module would show `revive`'s issue and hide `depguard`'s).
- **Fuzzing**: the parsers of untrusted input have fuzz targets: `FuzzParse` (`libs/keyscope`: no panic, errors are
  `*ParseError`, a grant parses back from its `Scopes`) and `FuzzValidateCron` (`internal/jobs`: no panic, the
  normalized cron validates again to itself). The deterministic gate is their seed corpus: the `f.Add` seeds plus the
  committed files in the package's `testdata/fuzz/<FuzzX>/`, which plain `go test` (so `make test`) runs as test cases.
  `make fuzz` explores beyond the seeds and is random, so it runs in the `fuzz` job of `.github/workflows/weekly.yml`
  (weekly and on demand), never on PRs. That job caches the corpus it generates (`$(go env GOCACHE)/fuzz`) between runs,
  also after a failing run (GitHub may evict it before the next weekly run, which then starts from the seeds), and on a
  failure uploads the new `testdata/fuzz` files as the `fuzz-failing-inputs` artifact. Commit such an input to its
  package's `testdata/fuzz/<FuzzX>/` together with the fix, so it stays part of the gate. Locally, `go test -fuzz`
  writes a failing input there itself. Table tests are enough for small helpers; add a fuzz target when a function
  parses input a client controls.

## CI vs local

CI (`.github/workflows/ci.yml`, the `ci / verify` check) runs on every PR, and only on PRs (a merge to `main` is not
re-checked; it already passed as a PR). `weekly.yml` runs `make verify` on `main` weekly and after a Go dependency bump
(see below). A new push to a PR cancels the PR's run still going. CI's one job sets up Go (`go-version-file: go.mod`,
which installs the Go of its `toolchain` line) and Node (`node-version-file: webui/.nvmrc`), then runs `make tools`,
`make ui-prepare`, `make verify` and, also after a failing verify, `make secrets-range BASE=HEAD^1` (HEAD is the PR's
merge commit, HEAD^1 the base branch tip it merges into), which needs the checkout's whole history (`fetch-depth: 0`).
`secrets-range` is the one PR check outside `verify`, since only a PR has a base to compare with; run it locally with
`BASE=main`. Locally, `make tag` runs `make verify`, `make vuln` and `make ui-audit` on the commit it tags, before it
creates the tag ([releasing.md](releasing.md)), and you run the shorter `make check` by hand while you work. Every CI
`run:` step that runs a check is a make target, with no tool action and no install step of its own, so CI runs exactly
the local checks with the pins of the `Makefile`, `tools/go.mod` and `webui/.nvmrc`. Three steps that are not make
targets run no check. One reads a pin through make: it echoes `make -s print-GOLANGCI_LINT_VERSION` into `GITHUB_OUTPUT`
for the cache key below. One touches the restored Go build cache (below). The last runs nothing: it registers
`.github/golangci-lint-matcher.json`, which turns the issues `make lint` prints into inline PR annotations. A target
added to `verify` reaches CI without a workflow change; never add a CI-only check. CI does not run the benchmarks,
`make package-ui` or Postgres (`make test-alldbs` stays local, known debt).

`.github/workflows/weekly.yml` runs weekly and on demand, never on PRs, with four jobs and `contents: read`: `cache`
(`make verify` on `main`, then it saves the caches below), `vuln` (`make vuln`, with the Go of the `toolchain` line of
`go.mod`), `ui-audit` (`make ui-audit`, with the Node of `webui/.nvmrc`) and `fuzz` (`make fuzz`, see Fuzzing above). A
push to `main` that changes `go.mod`, `go.sum`, `tools/go.mod` or `tools/go.sum` runs `cache` and `vuln` only. A failed
run is reported by GitHub's default notification, and opens no issue.

**Caches: `main` writes, PRs only restore.** A PR reads its own caches and those of `main`, so only a cache saved on
`main` helps every PR. The `cache` job saves two, weekly and on a Go dependency bump: the Go build and module caches
(`~/.cache/go-build`, `~/go/pkg/mod`; key `go-<os>-<go version>-<run id>`) and golangci-lint's analysis
(`~/.cache/golangci-lint`; key `golangci-lint-<os>-<linter version>-<run id>`). It starts cold, so old modules do not
pile up, and saves also after a failing verify, but only on `main` and only when verify ran. `ci.yml` restores the
newest entry by the key's prefix, even when the PR's `go.sum` differs, and never saves, so a PR cannot poison what other
PRs read. It restores before `make tools`, since unpacking over downloaded modules fails. It then touches the files of
`~/.cache/go-build`: Go deletes entries unused for 5 days, and a restored file keeps its saved time. Keep the prefixes
and the `path` lists of both workflows the same, in the same order, or the restore never hits. A golangci-lint bump
leaves PRs without the lint cache until the next `weekly` run, and GitHub evicts a cache nobody read for 7 days: a PR
then runs cold, which is no failure. npm is not cached, and `release.yml` uses no cache at all.

Every workflow pins each action `uses:` to a full commit SHA with its version in a
comment, checks out with `persist-credentials: false`, and grants write permissions per job (`release.yml`), never for
the whole workflow. `make lint-actions` (zizmor) fails on an action `uses:` that is not pinned to a SHA, on an image
(`docker://` in `uses:`, the image of `container:` or `services:`) with no tag or the `:latest` tag (any other tag
passes, so no image has to be pinned to a digest; none are used today), on a checkout that does not set
`persist-credentials` (an explicit `true` passes), and, in a workflow with more than one job, on workflow-level write
permissions that a job inherits because it sets no `permissions:` of its own. The version comment, the `false` of
`persist-credentials`, and workflow-level write permissions that every job overrides or that the one job of a workflow
inherits, are conventions that reviewers check. Take a new pin's SHA from the action's own tag. The remaining planned
verify fixes are in the project's task tracker (galdr, project REFAPP); follow them rather than inventing another
scheme.

## Test layers

| Layer | Where | Protects |
|---|---|---|
| Modules | `internal/*/…_test.go` | business rules and persistence on every db: validation, max lengths fit the column, data survives a new `Service` on the same db, cancelled contexts, tenant isolation, fail-closed without a tenant, concurrent provisioning |
| Router | `app/router/*_test.go` | real modules on one SQLite file, no mocks: auth methods, isolation over HTTP, `404` vs `405`, UI catch-all |
| Contract | `app/router/openapi_test.go` | spec ⇄ routes coverage and response schemas ([api.md](api.md)) |
| Client | `app/router/client_test.go`, `libs/client` | `libs/client` against the real router; client error decoding |
| Process | `app/cmd/*_test.go` | config precedence and validation, bind errors, forced close of stuck handlers, one failing server stopping all, `runServer` wiring |
| Libs | `libs/**/…_test.go` | each lib alone, no app fixtures |
| UI | `webui/src/__tests__/` | views and `apiError.ts` (Vitest + jsdom) |
| UI scripts | `webui/scripts/*.spec.ts` | the npm license policy: SPDX expressions, overrides, reading `zarf/allowedLicenses.json` |

## Conventions

- **Module tests use the real database, not mocks**: `TestMain` registers the testdbs targets, `forEachDB` runs the
  body once per db with a fresh database ([database.md](database.md)).
- **Fixed clocks**: inject `Cfg.Now` (`fixedClock` advances one second per call) instead of sleeping or comparing
  with `time.Now`.
- **Handler-level tests go through the router** built with `router.New`, so middleware, the guard and problem+json
  mapping are exercised as in production.
- **Test requests, listeners and dials carry `t.Context()`**: `httptest.NewRequestWithContext(t.Context(), ...)`,
  `net.ListenConfig.Listen`, `net.Dialer.DialContext` (`noctx` rejects the context-free forms).
- **Test files resolve repo files relative to themselves** (`runtime.Caller`), never relative to `go test`'s working
  directory (see `specDoc` in `openapi_test.go`).
- Table-driven tests are welcome; their branching is why the complexity linters skip test files.
- A new tenant-scoped module copies `TestTenantIsolation` and `TestNoTenantFailsClosed` from `internal/notes`.
