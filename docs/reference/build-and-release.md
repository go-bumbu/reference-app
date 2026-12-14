# Build and release — verify gates, CI and release process, goreleaser, deb, container image

How a new app checks its quality and ships. Copy the `Makefile`, `tools/`, `webui/.nvmrc`, `.golangci.yaml`,
`.spectral.yaml`, `_typos.toml`, `.gitleaks.toml`, `.gitleaks-worktree.toml`, `.testcoverage.yml`, `lefthook.yml`, `zarf/allowedLicenses.json`,
`.github/workflows/{ci,release,fuzz,vuln}.yml`, `.github/golangci-lint-matcher.json`, both `.goreleaser*.yaml` files and
`zarf/{packaging,docker}/`, and give your `go.mod` a `toolchain` line (`go mod edit -toolchain=go1.x.y`). Then apply
the renames in [README.md](README.md). Background:
[../agents/testing.md](../agents/testing.md) and [../agents/releasing.md](../agents/releasing.md).

## Local gates

| Target | Runs |
|---|---|
| `make test` / `make test-alldbs` | Go tests with `-race` (needs cgo) and `-shuffle` on a fixed seed (`TEST_SHUFFLE`, `on` for a random order); the second adds Postgres through testdbs (needs docker) |
| `make lint` | golangci-lint v2, the release binary pinned by `GOLANGCI_LINT_VERSION` and downloaded into `bin/` (`make tools`); checks formatting too |
| `make fmt` | `golangci-lint fmt` with the same binary: rewrites the Go files with the formatters of `.golangci.yaml`; the fix for `make lint`, not part of `verify` |
| `make lint-sh` | shellcheck, pinned by `SHELLCHECK_VERSION`, on every committed `*.sh` (the deb's `zarf/packaging/` scripts) |
| `make lint-actions` | actionlint (pinned in `tools/go.mod`, with the pinned shellcheck for `run:` blocks) and zizmor `--offline` (pinned by `ZIZMOR_VERSION`) on `.github/workflows` |
| `make spell` | typos, pinned by `TYPOS_VERSION`, on every file git does not ignore; exclusions and allowed words in `_typos.toml` |
| `make secrets` | gitleaks (pinned in `tools/go.mod`) on the working tree, untracked files included (`gitleaks dir .`); `.gitleaks-worktree.toml` extends `.gitleaks.toml` and allowlists only the gitignored build, dependency and local data paths |
| `make secrets-range` | gitleaks on the commits `BASE..HEAD` (`BASE=<commit>`), merge commits through `--remerge-diff`, with the strict `.gitleaks.toml` (default rules, no allowlist, so a file forced in with `git add -f` is scanned): CI runs it with `BASE=HEAD^1` on the PR's merge commit, so a secret added and removed again inside a branch fails; not part of `verify`, which has no base |
| `make vuln` | govulncheck (pinned in `tools/go.mod`) on `./...`: fails on a known vulnerability the code reaches, in a module or the standard library of the Go of the `toolchain` line of `go.mod`, or of `go<go line>` when it has none (`go1.26.0` for a `go 1.26` line without a patch number, which no toolchain is named after), since `go mod tidy` drops a `toolchain` line equal to the `go` line (it puts that toolchain's `bin/` first on `PATH` with `GOTOOLCHAIN=local` and `GOROOT` set to its root, which a `GOROOT` exported by the shell would otherwise override, so it scans the Go the release builds with, whatever Go is installed), once per platform the release ships (`VULN_PLATFORMS`, kept in sync with both `.goreleaser*.yaml` files, with `GOOS`/`GOARCH` and `CGO_ENABLED=0`; the host-built govulncheck binary from `go tool -n`, since `GOOS` set for `go tool` would build one the host cannot run), every platform scanned before it fails; not part of `verify`, since the database changes over time, but run daily by `vuln.yml` and by `make tag` before it changes any tag |
| `make spec-lint` | spectral on the OpenAPI spec |
| `make ui-lint` | ESLint on `webui/` (`webui/eslint.config.js`: the recommended ESLint, typescript-eslint and vue rules, then eslint-config-prettier); a warning fails it |
| `make ui-fmt-check` | `prettier --check` on `webui/` |
| `make ui-type-check` | `vue-tsc --noEmit` |
| `make ui-test` | Vitest; in `check` |
| `make ui-coverage` | Vitest with the coverage thresholds of `webui/vitest.config.ts`; in `verify`, in place of `ui-test` |
| `make ui-audit` | `npm audit --omit=dev --audit-level=high` on the UI's production dependencies; not part of `verify`, for the reason `vuln` is not, but run daily by the `ui-audit` job of `vuln.yml` and by `make tag` |
| `make ui-build` | `npm run build` into the gitignored `webui/dist`, after `make ui-prepare`; catches a broken production build without touching the embedded UI |
| `make mod-verify` | `go mod download` + `go mod verify`: the module cache matches `go.sum` |
| `make tidy-check` | `go mod tidy -diff` for `go.mod` and `go -C tools mod tidy -diff` for `tools/go.mod`: fails when either is not tidy |
| `make go-floor-check` | the `go` line of `go.mod` is not above `GO_FLOOR`, the minimum Go your consumers inherit |
| `make check` | the fast gates `CHECK_TARGETS`: tidy-check, lint, test (with `-race`), ui-lint, ui-fmt-check, ui-type-check, ui-test; the pre-commit hook of `lefthook.yml` runs it |
| `make hooks` | `lefthook install` (pinned in `tools/go.mod`): installs the hooks of `lefthook.yml`; refuses when git's `core.hooksPath` is set, and never forces |
| `make verify` | every gate, `VERIFY_TARGETS`: mod-verify, go-floor-check, tidy-check, lint, test, license-check, lint-sh, lint-actions, spell, secrets, coverage, spec-lint, ui-lint, ui-fmt-check, ui-type-check, ui-coverage, ui-build |
| `make fuzz` | every fuzz target for `FUZZTIME` (10s) each; random, so not part of `verify` |

- **Coverage gate: at least 70% per package and 85% in total** across `internal/` and `libs/`, checked by
  `go-test-coverage` (pinned in `tools/go.mod`) with the thresholds and exclusions of `.testcoverage.yml`. `app/`
  and `main.go` are excluded, from the total too: `app/` is covered by router and process tests, which a
  per-package profile credits to the test's own package, so its numbers would only drag the total down. Raise the
  thresholds over time, and never lower them to get a green build.
- **Lint**: the `standard` linters plus `gosec`, complexity limits (`gocyclo` 15, `gocognit` 15, `nestif` 6, all skipped
  in tests), correctness linters (`errorlint`, `nilerr`, `nilnil`, `bodyclose`, `noctx`, `contextcheck`, `rowserrcheck`,
  `sqlclosecheck`, `forcetypeassert`, `exhaustive`; tests included), idiom and modern Go linters (`gocritic` with its
  default checks plus the `diagnostic` tag, `revive` with its default rules, `modernize`, `intrange`, `perfsprint`,
  `usestdlibvars`, `unconvert`, `unparam`, `errname`; tests included), the test linters `tparallel` and `thelper` (with
  an `exclusions.rules` entry for test bodies passed to a per-database runner such as `forEachDB`, where `t.Helper()`
  would hide the failing line), docs linters (`revive`'s default rules `exported` and `package-comments` want a doc
  comment on every package and exported name, `internal/` included; `godot` with its default scope, `declarations`;
  `misspell`), `depguard` with the layer rules ([project-layout.md](project-layout.md) → "Making the tiers visible"; its
  deny entries name the module path, marked `# TODO replace`), and `nolintlint` set so every `//nolint` names its linter
  and gives a reason. The `formatters:` section adds `gofumpt` and `gci` (groups: standard, default, `localmodule`) to
  the same run, so an unformatted file fails `make lint`; `localmodule` reads the module path from `go.mod`, so nothing
  needs renaming. Set `issues.max-same-issues` and `issues.max-issues-per-linter` to `0` and `issues.uniq-by-line` to
  `false`, so a run lists every issue: the defaults hide all but 3 issues with the same text (every formatter issue has
  the same text), and all but one issue per line (a blank import of a sibling module shows `revive` and hides
  `depguard`).
- **License check**: one list, `zarf/allowedLicenses.json`, for both ecosystems. `go-licence-detector` checks every
  Go module, indirect ones included, against its `allowlist` and `maybelist`; `webui/scripts/license-check.mjs`
  checks the UI's production npm packages against the same lists, plus the npm-only `npmOverrides` for a package
  whose metadata is wrong. `make license-check` runs both. Review the list for your project's license. It and `go-test-coverage` are pinned in
  `tools/go.mod`, a separate module that keeps tool dependencies out of the main `go.mod`, and run through
  `go tool -modfile=tools/go.mod`.
- **Tool pins**: the Makefile pins golangci-lint, goreleaser, shellcheck, typos and zizmor as `*_VERSION` variables;
  `make tools` downloads their release binaries into `bin/` with the version in the file name, checked against the
  release's checksums, and the targets that use them fetch them on first use. shellcheck, typos and zizmor publish no
  checksums file, so their sha256 per platform is pinned next to the version (`SHELLCHECK_SHA256_<os>_<arch>`,
  `TYPOS_SHA256_<os>_<arch>`, `ZIZMOR_SHA256_<os>_<arch>`): update those with the version. `make print-VAR` prints a pin
  or path for CI. Add `/bin/` to your `.gitignore`: `make tag` and goreleaser refuse a dirty tree. Go tools (actionlint,
  gitleaks, govulncheck, go-licence-detector, go-test-coverage, lefthook) go in `tools/go.mod`, spectral's version in `SPECTRAL_VERSION` (run through
  npx), and Node's in `webui/.nvmrc`, which setup-node reads through `node-version-file`. Go's own version is the
  `toolchain` line of `go.mod` (`go mod edit -toolchain=go1.x.y`): setup-go installs it through
  `go-version-file: go.mod` in every workflow, and `make vuln` scans its standard library, so that one edit moves CI,
  the release and the scan together. The workflows hold no tool version of their own: they run `make tools` and the
  make targets.
- `verify` runs every target, collects the failures and fails at the end, so one run reports all of them. `check`
  runs its shorter list the same way; `verify` does not call `check`, so the tests run once.
- `make test` writes one cover profile and `make coverage` gates on it, so `verify` runs the suite once.
- `check-git-clean` (a guard of `make tag`) fails when `git status --porcelain` prints anything, untracked files
  included, and lists the dirty files.

## CI and release process

The path from a change to a published release:

1. **Open a PR.** The `ci` workflow runs `make verify` on it. Run `make verify` locally first: it is the same run.
2. **Merge.** Squash-merge once every check is green. `main` gets no CI run of its own. It only receives merged
   PRs, so a green PR stands in for a green `main`.
3. **Tag.** `make tag version="vX.Y.Z"` on an up-to-date `main` runs `make verify`, `make vuln` and `make ui-audit`, then creates
   and pushes an annotated tag on the commit it verified.
4. **Release.** The tag starts `release.yml`, which builds and publishes with goreleaser. It runs no tests,
   because the PRs that built this `main` already did, and `make tag` verified the tagged commit.

CI runs every check once, on the PR, and `make tag` runs them again locally on the commit it tags. A green PR only
stands in for a green `main` while nothing reaches `main` without a PR, so set this up on the repo when you copy it:

- **Protect `main`**: no direct pushes, and require the `ci / verify` check before merging.
- **Require the branch to be up to date before merging**, or use a merge queue. Otherwise two PRs that each pass
  can break `main` together, and nothing notices until the next PR runs.
- Keep `make tag`'s guards. It refuses with a version outside `vX.Y.Z[-pre]` (because `release.yml` only fires on
  `v*.*.*` tags), off `main`, or with a dirty tree (untracked files included), in that order, the cheap checks
  first, and then runs `verify`, `vuln` and `ui-audit`, all before any tag is deleted or created. They are recipe lines, not prerequisites, which `make -j` could run in parallel. It
  reads HEAD's SHA into a target-specific `TAG_SHA :=` before `verify` starts and tags that SHA, so a commit made
  during a long `verify` is never tagged unverified.

### CI (`.github/workflows/`)

- `ci.yml` (PRs only): one job, `verify`. It sets up Go (`go-version-file: go.mod`) and Node
  (`node-version-file: webui/.nvmrc`), then runs `make tools`, `make ui-prepare` and `make verify`. `verify` runs
  every check and reports every failure, so one job loses nothing to a job per check, and a target added to `verify`
  reaches CI without a workflow change. `ui-build` in `verify` catches a broken production build before a tag does;
  `package-ui` stays out, since it reinstalls `node_modules` and overwrites the embedded UI. Last, also after a
  failing `verify`, it runs `make secrets-range BASE=HEAD^1`: the checkout is the PR's merge commit, whose first parent
  is the tip of the branch the PR merges into, so the range is the PR's commits plus the merge commit, never a commit
  of the base branch (a `base.sha` range would also take in base commits pushed since, and a force-pushed base can
  leave `base.sha` on no ref). `make secrets` in `verify` sees only the working tree, so this catches a secret added
  and removed again inside the branch. The checkout fetches the whole history (`fetch-depth: 0`) for it.
- `release.yml`: runs on `v*.*.*` tags only, with the goreleaser pinned in the Makefile (`make tools`, then
  `"$(make -s print-GORELEASER)" release --clean`). Its jobs ask for their own write permissions (the workflow
  grants none), and setup-go and setup-node cache nothing, so a release never restores a cache another run wrote.
- `fuzz.yml` (daily and `workflow_dispatch`, never on PRs): `make fuzz`, 10s per fuzz target. Fuzzing is random, so
  it is no gate; the gate is the committed seed corpus in each package's `testdata/fuzz/`, which `make test` runs.
  It caches `$(go env GOCACHE)/fuzz` between runs, also after a failing run, so fuzzing resumes instead of restarting
  from the seeds, and on a failure uploads the new `testdata/fuzz` files as an artifact. A human commits that input
  with its fix, so the workflow needs only `contents: read`.
- `vuln.yml` (daily and `workflow_dispatch`, never on PRs): `make vuln` with the Go of the `toolchain` line of `go.mod`,
  and `make ui-audit` in a second job with the Node of `webui/.nvmrc`. Not a PR gate,
  because the vulnerability database changes over time and a gate must give a commit the same result every day.
  A failed run is reported by GitHub's default notification for scheduled runs and opens no issue, so the workflow
  needs only `contents: read`.
- Every `run:` step of `ci.yml` that runs a check is a make target, with the same pinned tools as a local run, and
  no step uses a tool action (such as golangci-lint-action or gitleaks-action, which needs a paid license for an
  organisation) or an install step of its own, so CI and local cannot drift. Keep it that way: a tool version or a
  CI-only check written into a workflow drifts from the local one. Two steps that are not make targets run no check.
  One reads a pin through make: it echoes `make -s print-GOLANGCI_LINT_VERSION` into `GITHUB_OUTPUT` for the
  analysis cache key below. The other runs nothing: it registers the problem matcher
  `.github/golangci-lint-matcher.json` (`echo "::add-matcher::…"`) before `make verify`, so the
  `file:line:col: message (linter)` lines of `make lint` show as inline PR annotations.
- Every workflow pins each action `uses:` to a full commit SHA with its version in a comment (take the SHA from the
  action's own tag) and checks out with `persist-credentials: false`. `make lint-actions` enforces the SHA pin with
  zizmor, and fails a checkout that does not set `persist-credentials` (an explicit `true` passes, so the `false` is
  a convention that reviewers check, like the version comment). zizmor also fails an image (`docker://` in `uses:`,
  the image of `container:` or `services:`) with no tag or the `:latest` tag; any other tag, such as `postgres:16`,
  passes, so no image has to be pinned to a digest. None are used today. `make lint-actions` also checks the syntax
  and the `run:` shell with actionlint, so CI checks its own workflows through `make verify`.
- `ci.yml` caches golangci-lint's analysis (`~/.cache/golangci-lint`) with `actions/cache`, keyed on the pin
  (`make -s print-GOLANGCI_LINT_VERSION`) and the `go.sum` hash, so a lint run rechecks only what changed.
- When the repo grows a second component (a desktop app, a website), add its checks to `make verify`, so the one
  `ci / verify` job runs them too. *(aether instead gives each component its own workflow: `server.yml`,
  `webui.yml`, `player.yml`)*
- **A job that must run after the release goes inside `release.yml`** with `needs:`. goreleaser publishes with
  `GITHUB_TOKEN`, and events caused by that token start no workflows, so `on: release` never fires. *(aether: the
  GitHub Pages `site` job)*

### Release (`make tag` → `release.yml` → goreleaser)

- Linux and windows build on Ubuntu (`.goreleaser.yaml`) and create the GitHub release. macOS builds on a macOS
  runner (`.goreleaser-darwin.yaml`, `needs: linux`) and appends to the same release.
- Both release jobs run `make tools` and `make package-ui` **before** goreleaser. The embedded UI is whatever is in
  `app/spa/files/ui` at build time.
- **Both jobs set `GORELEASER_CURRENT_TAG: ${{ github.ref_name }}`.** When a final tag shares a commit with an rc
  tag (`v1.0.0` and `v1.0.0-rc.1`), goreleaser would otherwise pick the rc and collide with its existing release.
- A prerelease (`-rc.1`) publishes like any release, but the image gets only its exact version tag, never
  `MAJOR.MINOR` or `latest`.
- `make tag` deletes and re-pushes an existing tag of the same name. Use that to retry a failed release, and
  never to re-tag a published version. Only the deletes may fail quietly (the tag may not exist); keep the final
  push without `|| true`, so a failed push fails `make tag` instead of leaving the remote tag deleted unnoticed.

Keep these build decisions:

- **`CGO_ENABLED=0` everywhere**: static binaries, no glibc floor, cross-compiled from one host. Check that
  `file dist/linux*/<app>` says "statically linked" before you add a dependency that might need CGO.
- **`CGO_ENABLED=0` alone does not guarantee a static binary.** A library that loads a C library at runtime through
  `purego` (aether: `gen2brain/webp`) still links the binary against glibc, and it then fails on Alpine with
  `no such file or directory`. Such libraries offer a build tag to turn this off (`nodynamic`); add it to every
  Linux build. The `file` check above catches this.
- The counter-example: codex uses the CGO SQLite driver, so its release is linux/amd64 only and inherits the build
  runner's glibc.
- **`GOAMD64` v1 and v3 only**: v4 does not start on CPUs without AVX-512.
- **`-s -w` plus `-X <module>/app/metainfo.{Version,BuildTime,ShaVer}`** in every build. Update the path after
  renaming the module.

## Debian package (`zarf/packaging/`, nfpm through goreleaser)

The binary goes to `/usr/bin/<app>`, and the config to `/etc/<app>/config.yaml` as a **conffile**, so admin edits
survive upgrades. A hardened systemd unit (`ProtectSystem`, `ReadWritePaths=/var/lib/<app>`, …) runs as a
dedicated system user created by `preinstall.sh`, with the database under `/var/lib/<app>` (mode 0750). `postinstall`
enables the service on install and restarts it on upgrade. A purge removes the config and the user, but **keeps the
data directory**. Rename the user, paths and unit file together.

Keep these details of the copied scripts:

- `preremove` stops the service **only** when `$1 = remove`. On upgrade the service keeps running: replacing the
  binary under a running process is safe on Linux. Stopping it there would make `postinstall`'s `is-active` check see
  a stopped service and leave it down after every upgrade.
- `postinstall` restarts on upgrade **only if the service was active**, so an admin's choice to disable it
  survives.
- The unit passes `--config /etc/<app>/config.yaml` explicitly, so a stray `config.yaml` in the working directory
  cannot shadow the packaged one.

Lessons from aether's package:

- **Optional runtime tools are `Recommends`**, not `Depends`. apt installs them by default, and the app still
  starts without them ([server-lifecycle.md](server-lifecycle.md), optional dependencies).
- **The systemd sandbox breaks features without an error.** `ProtectSystem=strict` makes everything outside
  `ReadWritePaths` read-only. A feature that writes elsewhere (aether's tag editor writes into music folders) needs
  those paths added with `systemctl edit`. Say so in the docs. `MemoryDenyWriteExecute=true` breaks any JIT (aether
  runs a wasm module with wazero, so it sets it to `false`).
- Two amd64 debs (v1 and v3) share one package name and architecture, and differ only by file name
  (`nfpms[].file_name_template`). That is fine for downloads. **If you ever serve them from an apt repository**, drop
  the v3 deb or give it its own suite, because apt sees two candidates for the same package.

## Container image (`zarf/docker/`, goreleaser `dockers_v2`)

The Dockerfile compiles nothing. goreleaser puts the prebuilt static binary in the build context, so the image is
Alpine (with `ca-certificates` and `tzdata`) plus the binary. It is multi-arch (amd64 + arm64) and runs as uid 1000
with `WORKDIR` and `VOLUME` at `/var/lib/<app>`. The baked-in config listens on `0.0.0.0:8080`, and
`<PREFIX>_*` env vars override it. `MAJOR.MINOR` and `latest` tags move only on non-prerelease versions. On GHCR the
first push creates a **private** package, and making it public is a one-time step in the package settings.

## License

The license ships in every archive, in the deb (`/usr/share/doc/<app>/LICENSE`) and as the image's
`org.opencontainers.image.licenses` annotation. reference-app is GPL-3.0. Set your own in all three places.

## Local release dry run

`make build` builds the current platform into `dist/` with the pinned goreleaser, always as a snapshot
(`build --snapshot`): it works on any commit, and a tagged one also gets a snapshot version. `--auto-snapshot`
would not do: it turns snapshot on only for a dirty tree, and the UI build writes gitignored files only, so on a
clean commit with no tag goreleaser fails. To run the whole release without publishing:
`make tools package-ui && "$(make -s print-GORELEASER)" release --snapshot --clean`.
