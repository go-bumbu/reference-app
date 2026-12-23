# Quality gates — every check a new app runs, where it runs, and the rules to keep

How a new app proves a change is good before it merges or ships. Copy the `Makefile`, `tools/`, `webui/.nvmrc`,
`.golangci.yaml`, `.spectral.yaml`, `_typos.toml`, `.gitleaks.toml`, `.gitleaks-worktree.toml`, `.testcoverage.yml`,
`zarf/allowedLicenses.json`, `webui/eslint.config.js`, `webui/.prettierrc.json`,
`webui/tsconfig.json`, `webui/vitest.config.ts`, `webui/scripts/license-check.mjs`, `webui/Makefile`, the scripts of
`webui/package.json` (they set the flags of the UI gates), `.github/workflows/{ci,weekly}.yml` and
`.github/golangci-lint-matcher.json`, and give your `go.mod` a `toolchain` line (`go mod edit -toolchain=go1.x.y`).
Then apply the renames in [README.md](README.md). Background, with the full detail of every gate:
[../agents/testing.md](../agents/testing.md). How a green `verify` becomes a release: [build-and-release.md](build-and-release.md).

## Where each gate runs

A gate is a make target. The same target runs on a laptop, in CI and in `make tag`, with the same pinned tools.

| When | Runs | Purpose |
|---|---|---|
| While you work | `make check`, by hand (no git hook runs it) | the fast gates: tidy-check, lint, test, ui-lint, ui-fmt-check, ui-type-check, ui-test |
| Every PR | `make verify`, then `make secrets-range BASE=HEAD^1` (`ci.yml`, the `ci / verify` check) | every deterministic gate, plus a secret scan of each commit of the PR |
| Every tag | `make verify`, `make vuln`, `make ui-audit` (`make tag`, before it creates the tag) | the full set on the exact commit that ships |
| Weekly, on `main` | `make vuln`, `make ui-audit`, `make fuzz`, and `make verify` (`weekly.yml`) | checks whose result changes over time or is random; `verify` fills the caches the PRs restore and re-checks `main` |
| A Go toolchain or dependency bump on `main` | `make verify` and `make vuln` (`weekly.yml`) | rebuild the caches at once, scan the new dependencies |
| By hand | `make test-alldbs` (after a store or migration change), `make fuzz`, `make benchmark` | checks that need docker or take long |

**Before calling work done, run `make verify`.** Run `make test-alldbs` too when a store or migration changed.

## The gates

| Gate | Protects | Config |
|---|---|---|
| **Go code** | | |
| `make lint` | correctness, idioms, complexity, doc comments, layering (`depguard`), security (`gosec`) and formatting of the Go code | `.golangci.yaml`; pin `GOLANGCI_LINT_VERSION` |
| `make test` | behaviour: Go tests with `-race` (needs cgo and a C compiler) and `-shuffle` on a fixed seed; also the contract tests (spec ⇄ routes) and the fuzz seed corpus | the tests; `TEST_SHUFFLE` (`on` for a random order) |
| `make test-alldbs` | the module tests on Postgres too, through testdbs (needs docker; by hand, not in `verify`) | — |
| `make fuzz` | explores beyond the seed corpus, `FUZZTIME` (10s) per target; random, so not a gate (weekly, `weekly.yml`) | `FUZZTIME` |
| `make coverage` | test depth: per-package and total coverage of `internal/` and `libs/`, on the profile of `make test` | `.testcoverage.yml` |
| **Dependencies and supply chain** | | |
| `make mod-verify` | the module cache matches `go.sum` | — |
| `make tidy-check` | `go.mod`/`go.sum` and `tools/go.mod`/`tools/go.sum` are tidy | — |
| `make go-floor-check` | the `go` line of `go.mod` stays at or below `GO_FLOOR`, the Go version consumers inherit | `GO_FLOOR` |
| `make license-check` | every Go module and every production npm package has an allowed license | `zarf/allowedLicenses.json` |
| `make vuln` | no known vulnerability that the code reaches, per release platform (not in `verify`) | `VULN_PLATFORMS`, kept in sync with the builds of both `.goreleaser*.yaml` files; the `toolchain` line |
| `make ui-audit` | no high or critical advisory in the UI's production npm packages (not in `verify`) | — |
| **Repository hygiene** | | |
| `make spell` | typos in docs, comments, strings and identifiers | `_typos.toml` |
| `make secrets` | no secret in the working tree, untracked files included | `.gitleaks-worktree.toml` (extends `.gitleaks.toml`) |
| `make secrets-range` | no secret in any commit of `BASE..HEAD` (CI runs it on each PR; not in `verify` or `make tag`) | `.gitleaks.toml` |
| `make lint-sh` | committed shell scripts (the deb scripts in `zarf/packaging/`) | pin `SHELLCHECK_VERSION` |
| `make lint-actions` | workflow syntax, `run:` shell, and workflow security: SHA-pinned actions, `persist-credentials`, permissions | pin `ZIZMOR_VERSION`; actionlint in `tools/go.mod` |
| **API contract** | | |
| `make spec-lint` | the OpenAPI spec follows the ruleset; a warning fails it | `.spectral.yaml`; pin `SPECTRAL_VERSION` |
| **Web UI** | | |
| `make ui-lint` | ESLint; a warning fails it | `webui/eslint.config.js` |
| `make ui-fmt-check` | Prettier formatting | `webui/.prettierrc.json` |
| `make ui-type-check` | `vue-tsc --noEmit` on sources, specs and scripts | `webui/tsconfig.json` |
| `make ui-test` / `make ui-coverage` | Vitest specs; `ui-coverage` adds the thresholds and runs in `verify` in place of `ui-test` | `webui/vitest.config.ts` |
| `make ui-build` | the production build still works, without touching the embedded UI | — |

`make fmt` (Go) and `make -C webui fmt` (UI) fix a formatting failure. They are not gates.

## How `check` and `verify` run

- Each one is a list in the `Makefile` (`CHECK_TARGETS`, `VERIFY_TARGETS`) run by the `run-gates` macro. It runs
  every target, collects the failures and fails at the end, so one run reports all of them.
- `verify` does not call `check`. `make test` writes one cover profile and `make coverage` gates on it, and
  `ui-coverage` replaces `ui-test`, so `verify` runs each test suite once.
- `verify` holds only deterministic gates: the same commit gives the same result every day. `vuln` and `ui-audit`
  depend on a database that changes, and `fuzz` is random, so they run on a schedule and in `make tag` instead.
- `secrets-range` needs a base commit, so only CI runs it on a PR. Locally, run it with `BASE=main`.
- The UI gates and the npm half of `license-check` read `webui/node_modules`, so run `make ui-prepare` once first.

## Lint

The `standard` linters plus `gosec`, and these groups:

- **Complexity**: `gocyclo` 15, `gocognit` 15, `nestif` 6, all skipped in tests.
- **Correctness**, tests included: `errorlint`, `nilerr`, `nilnil`, `bodyclose`, `noctx`, `contextcheck`,
  `rowserrcheck`, `sqlclosecheck`, `forcetypeassert`, `exhaustive`.
- **Idiom and modern Go**, tests included: `gocritic` with its default checks plus the `diagnostic` tag, `revive` with
  its default rules, `modernize`, `intrange`, `perfsprint`, `usestdlibvars`, `unconvert`, `unparam`, `errname`.
- **Tests**: `tparallel` and `thelper`, with an `exclusions.rules` entry for test bodies passed to a per-database
  runner such as `forEachDB`, where `t.Helper()` would hide the failing line.
- **Docs**: `revive`'s default rules `exported` and `package-comments` want a doc comment on every package and
  exported name, `internal/` included; `godot` with its default scope, `declarations`; `misspell`.
- **Layering**: `depguard` with the layer rules ([project-layout.md](project-layout.md) → "Making the tiers
  visible"). Its deny entries name the module path, marked `# TODO replace`.
- **Suppressions**: `nolintlint`, set so every `//nolint` names its linter and gives a reason.

The `formatters:` section adds `gofumpt` and `gci` (groups: standard, default, `localmodule`) to the same run, so an
unformatted file fails `make lint`. `localmodule` reads the module path from `go.mod`, so nothing needs renaming.

Set `issues.max-same-issues` and `issues.max-issues-per-linter` to `0` and `issues.uniq-by-line` to `false`, so a
run lists every issue. The defaults hide all but 3 issues with the same text, and every formatter issue has the same
text. They also hide all but one issue per line: a blank import of a sibling module shows `revive` and hides
`depguard`.

## Coverage

- **Go: at least 70% per package and 85% in total** across `internal/` and `libs/`, checked by `go-test-coverage`
  (pinned in `tools/go.mod`) with the thresholds and exclusions of `.testcoverage.yml`. `app/` and `main.go` are
  excluded, from the total too. Router and process tests cover `app/`, but a per-package profile credits the test's
  own package, so the numbers of `app/` would only drag the total down. A package without tests is in the profile at
  0% and fails.
- **UI**: the `coverage.thresholds` of `webui/vitest.config.ts` are a floor for the whole UI. reference-app set them
  to its own coverage, rounded down to a multiple of 5. A new app sets them the same way once it has specs.
- Raise the thresholds as coverage grows. Never lower one to get a green build: write the missing tests.

## License check

One list, `zarf/allowedLicenses.json`, serves both ecosystems. `go-licence-detector` checks every Go module, indirect
ones included, against its `allowlist` and `maybelist`. `webui/scripts/license-check.mjs` checks the UI's production
npm packages against the same lists, plus the npm-only `npmOverrides` for a package whose metadata is wrong.
`make license-check` runs both. Review the list for your project's license, and ask before you widen it.

## Tool pins

- The Makefile pins golangci-lint, goreleaser, shellcheck, typos and zizmor as `*_VERSION` variables. `make tools`
  downloads their release binaries into `bin/` with the version in the file name, checked against the release's
  checksums, and the targets that use them fetch them on first use.
- shellcheck, typos and zizmor publish no checksums file, so their sha256 per platform is pinned next to the version
  (`SHELLCHECK_SHA256_<os>_<arch>`, `TYPOS_SHA256_<os>_<arch>`, `ZIZMOR_SHA256_<os>_<arch>`). Update those with the
  version. `make print-VAR` prints a pin or path for CI.
- Add `/bin/` to your `.gitignore`: `make tag` and goreleaser refuse a dirty tree.
- Go tools (actionlint, gitleaks, govulncheck, go-licence-detector, go-test-coverage) go in `tools/go.mod`,
  a separate module that keeps tool dependencies out of the main `go.mod`. They run through
  `go tool -modfile=tools/go.mod`. Change them with `go -C tools get -tool <module>@<version>`. Pick a version whose
  `go` line is not above the one of `go.mod`.
- Spectral's version is `SPECTRAL_VERSION` (run through npx), and Node's is in `webui/.nvmrc`, which setup-node reads
  through `node-version-file`.
- Go's own version is the `toolchain` line of `go.mod`. setup-go installs it through `go-version-file: go.mod` in
  every workflow, and `make vuln` scans its standard library, so that one edit moves CI, the release and the scan
  together.
- The workflows hold no tool version of their own: they run `make tools` and the make targets.

## Rules every copy keeps

- **Every check is a make target.** CI runs make targets only, with no tool action and no install step of its own,
  so CI and a local run cannot drift. Never add a CI-only check.
- **Fix a finding; do not silence it.** A `//nolint` names its linter and says why. An ESLint rule goes off only
  with a comment in `webui/eslint.config.js` that says why it is wrong here. A typos false positive goes in
  `_typos.toml` with a comment. A test secret is made at runtime, or its line gets a `gitleaks:allow` comment.
- **Never lower a threshold or exclude a package** to make a change pass.
- **Keep `verify` deterministic.** A check that depends on the network state or on chance goes on a schedule and in
  `make tag`, not in `verify`.
- **Fuzz the parsers of untrusted input.** Give each one a fuzz target with seeds. `make test` runs the seed corpus
  as a gate, and a failing input from `weekly.yml` gets committed to `testdata/fuzz/` with its fix.
- **Protect `main`** and require the `ci / verify` check, so nothing reaches `main` without the gates
  ([build-and-release.md](build-and-release.md) → "CI and release process").

## Adding, changing or dropping a gate

- **Add a gate**: write a make target that exits non-zero on failure. Add it to
  `VERIFY_TARGETS`, and to `CHECK_TARGETS` too when it takes seconds. It then reaches `make check`, CI and
  `make tag` with no other change. Pin its tool as above.
- **A second component** (a desktop app, a website) adds its checks to `make verify` the same way, so the one
  `ci / verify` job runs them too. *(aether instead gives each component its own workflow: `server.yml`,
  `webui.yml`, `player.yml`)*
- **No UI**: drop the `ui-*` gates and the npm half of `license-check`; [README.md](README.md) → "When this template
  does not fit" lists every place. Keep Node for `spec-lint`.
- **No shell scripts**: keep `lint-sh`. It passes when `git ls-files '*.sh'` finds nothing, and it catches the first
  script you add.
- Update your own `docs/agents/testing.md` in the same change, so the docs list the gates the `Makefile` runs.

## Done when

- `make verify` passes on a fresh clone after `make tools` and `make ui-prepare`.
- A PR shows the `ci / verify` check, and `main` requires it.
- `weekly.yml` ran once green from `workflow_dispatch` on `main`, all four jobs. That run also saves the first caches the
  PRs restore.
- `make vuln` and `make ui-audit` pass, so the first `make tag` will not stop on them.
