# Developing reference-app

## Overview

The Go code lives in three tiers: `app/` (CLI, servers, handlers, wiring), `internal/` (business modules) and
`libs/` (agnostic foundation). The Vue web UI lives in `webui/`, packaging and sample config in `zarf/`, and the
OpenAPI contract and docs in `docs/`. [docs/agents/architecture.md](docs/agents/architecture.md) explains each
folder, the rules between them, and links to every topic doc. [docs/reference/](docs/reference/README.md) explains
how to build another app from this one.

## Prerequisites

- Go 1.21 or newer. A Go from 1.21 up to the `toolchain` line of `go.mod`, the Go CI and the release build with,
  switches by itself to that line (the go command downloads it; `GOTOOLCHAIN=auto`, the default). A newer Go is used
  as-is; set `GOTOOLCHAIN` to the line (today `GOTOOLCHAIN=go1.26.11`) to reproduce CI. `make vuln` runs
  the Go of the line itself, so the installed Go does not change its result
- Node (the version in `webui/.nvmrc`, `nvm use` reads it) and npm, for the web UI and the spec lint
- curl, tar, and sha256sum or shasum, for `make tools`
- docker, only for `make test-alldbs`

golangci-lint, goreleaser, shellcheck, typos, zizmor, actionlint, gitleaks, govulncheck, go-licence-detector, go-test-coverage and lefthook need no install: make fetches the pinned versions (see Tools).

## Common tasks

```sh
make help           # list all targets
make test           # fast Go tests
make test-alldbs    # Go tests on every database, Postgres included (needs docker)
make lint           # golangci-lint (the pinned binary of bin/), formatting included
make fmt            # format the Go code in place (gofumpt and gci), the fix for a formatting failure of make lint
make lint-sh        # shellcheck on the committed shell scripts (the pinned binary of bin/)
make lint-actions   # actionlint and zizmor on the GitHub workflows of .github/workflows
make spell          # typos on docs and code (allowed words in _typos.toml)
make secrets        # gitleaks on the working tree, untracked files included (config in .gitleaks-worktree.toml)
make secrets-range BASE=main  # gitleaks on the commits BASE..HEAD, as CI does with BASE=HEAD^1 on the PR merge commit (strict .gitleaks.toml)
make vuln           # govulncheck per release platform, on go.mod's Go (not in verify; daily in CI, and in make tag)
make tools          # download the pinned tools into bin/
make spec-lint      # lint the OpenAPI spec with spectral
make ui-lint        # web UI ESLint
make ui-fmt-check   # web UI Prettier check (make -C webui fmt fixes it)
make ui-type-check  # web UI type check (vue-tsc)
make ui-test        # web UI unit tests
make ui-coverage    # web UI unit tests with the coverage floor of webui/vitest.config.ts
make ui-audit       # npm audit of the web UI's production dependencies (not in verify; daily in CI, and in make tag)
make ui-build       # web UI production build into webui/dist (run make ui-prepare once first)
make check          # the fast gates: tidy-check, lint (formatting included), tests with -race, the UI lint, format, type and test gates
make verify         # the full check: tests, license check, lint, secret scan, coverage gates, spec lint, UI lint, format and type checks, UI build
```

Run `make check` while you work: it runs `tidy-check`, `lint`, `make test` and the fast UI gates (`ui-lint`,
`ui-fmt-check`, `ui-type-check`, `ui-test`), the gates that catch most failures. The UI gates need `make ui-prepare`
once.
`make hooks` installs a git pre-commit hook that runs it on every commit (see Git hooks below).
Run `make verify` before opening a PR. It runs every check and fails at the end if any failed, so one run
reports all of them. CI runs the same `make verify` on every PR, and only on PRs (the `ci` workflow: `make tools`,
`make ui-prepare`, `make verify`, then `make secrets-range BASE=HEAD^1`, the commits of the PR's merge commit that the
base branch does not have, so a secret added and removed again inside the branch fails too), so it runs exactly the local checks; it does not run Postgres. See
[docs/agents/testing.md](docs/agents/testing.md).

## Git hooks

```sh
make hooks          # install the hooks of lefthook.yml into .git/hooks, once per clone
```

The pre-commit hook runs `make check`, the same target you run by hand, and a failing check stops the commit
(`git commit --no-verify` skips it). It checks the working tree, not only the staged content, and stashes nothing:
unstaged changes are checked too, and stay where they are. lefthook is pinned in `tools/go.mod`; the hooks call it
through `go tool -modfile=tools/go.mod lefthook`, so nothing needs installing. `lefthook run pre-commit` runs the hook
without committing; with nothing staged, it skips the check.

`make hooks` runs plain `lefthook install`, which refuses when git's `core.hooksPath` is set
(`git config --get core.hooksPath` prints a directory, often from your global config): git then runs the hooks of
that directory, not `.git/hooks`. `make hooks` never passes `--force` (it would write lefthook's hooks into that
shared directory, for every repo) or `--reset-hooks-path` (it would unset your setting). Either have a hook of your
`core.hooksPath` directory call `go tool -modfile=tools/go.mod lefthook run pre-commit` in this repo, or run
`make check` yourself before you commit.

## Tools

Tool versions are pinned in one place, shared by local make and CI:

- **Release binaries** (golangci-lint, goreleaser, shellcheck, typos, zizmor): `GOLANGCI_LINT_VERSION`,
  `GORELEASER_VERSION`, `SHELLCHECK_VERSION`, `TYPOS_VERSION` and `ZIZMOR_VERSION` at the top of the `Makefile`.
  `make tools` downloads them into the gitignored `bin/`, the version in the file name, and checks them against the
  release's checksums; `make lint`, `make fmt`, `make build`, `make lint-sh`, `make lint-actions` and `make spell` fetch
  them on first use. To bump one, change the variable; the next run downloads the new version. shellcheck, typos and
  zizmor publish no checksums file, so their sha256 per platform is pinned in `SHELLCHECK_SHA256_<os>_<arch>`,
  `TYPOS_SHA256_<os>_<arch>` and `ZIZMOR_SHA256_<os>_<arch>`: update those together with the version, from the
  digests GitHub lists for the release assets.
- **Go tools** (actionlint, gitleaks, govulncheck, go-licence-detector, go-test-coverage, lefthook): `tools/go.mod`, a separate module, run through `go tool -modfile=tools/go.mod`.
  Bump with `go -C tools get -tool <module>@<version>` and `go -C tools mod tidy`. Never run
  `go mod tidy -modfile=tools/go.mod` (or `go get -modfile=...`) from the root: it acts on the main module.
  `make tidy-check` (part of `make verify`) fails when `go.mod` or `tools/go.mod` is not tidy.
- **spectral**: `SPECTRAL_VERSION` in the `Makefile`, run through npx.
- **Node**: `webui/.nvmrc`, which the workflows' setup-node reads through `node-version-file`.
- **Go**: the `toolchain` line of `go.mod`, which the workflows' setup-go reads through `go-version-file` and
  `make vuln` runs govulncheck with (that toolchain's `bin/` first on `PATH`, `GOROOT` set to its root), so CI, the
  release and the scan use one Go. When `go.mod` has no `toolchain` line, both read its `go` line instead, and agree
  only when it has a patch number: for `go 1.26.3` both use go1.26.3, but for `go 1.26` setup-go takes the newest
  1.26.x cached on the runner, else downloads the newest 1.26.x, while `make vuln` scans the first release, go1.26.0,
  so CI and the scan run different Go. Bump it with `go mod edit -toolchain=go1.x.y`, the one edit. The `go` line is
  the floor consumers need, held by `make go-floor-check`.

`make print-VAR` prints any of these, for example `make -s print-GORELEASER` prints the path of the pinned goreleaser.
CI runs the same `make tools` and make targets, so it never carries a tool version of its own.

## Run locally

```sh
make run            # start the service (auth proxy mode) with zarf/config.yaml, adding demo data on the first run
make ui-dev         # the web UI with hot reload, playing the auth proxy for `make run`
make run-ui         # build the web UI, then start the service with it embedded (auth none)
make clean          # delete dist/ and the local database, demo data included
```

The sample config listens on <http://localhost:8081>, with the observability server (`/metrics`, `/health`,
`/ready`) on `localhost:9090`. It uses SQLite under `zarf/appData/`. `make run` starts it in `Auth.Method: proxy`
(API keys on), for the Vite dev server to sign you in; `make run-ui` (or `make run RUN_AUTH=none`) uses `none`, so
every request is user `admin` of tenant `default` without a proxy.

On a fresh database, `make run` first runs `refapp seed`, which adds a demo tag tree and a few notes for that user,
then touches `zarf/appData/sqlite/.demo-data` so later runs skip it. `make clean` deletes the whole
`zarf/appData/sqlite/` directory, so the next `make run` starts over with fresh demo data.

For UI work with hot reload, run `make run` in one terminal and `make ui-dev` in another (run `make ui-prepare`
once first), then open the Vite URL. The dev server proxies `/api` to the backend and plays its auth proxy: it signs
every request in as `admin` of `default` (the demo data's user); `DEV_USER=alice DEV_TENANT=acme make ui-dev` picks
another identity. See [docs/agents/web-ui.md](docs/agents/web-ui.md).

## Build

```sh
make build          # build the web UI, then a snapshot binary for the current OS/arch into dist/ (any commit, tagged or not)
make clean          # remove dist/ and the local database of `make run`
```

Try the whole release locally without publishing:
`make tools package-ui && "$(make -s print-GORELEASER)" release --snapshot --clean`.

## Release

Releases are built in CI by goreleaser, triggered by pushing a `v*.*.*` tag:

```sh
make tag version="v1.2.3"   # on main with a clean tree; runs make verify, make vuln and make ui-audit, then (re)creates and pushes the tag
```

`make tag` checks the version format, that you are on `main` and that the tree is clean, then runs `make verify`,
`make vuln` and `make ui-audit` on the commit it tags, and tags only when every check passed. `main` only receives merged PRs, which the `ci` workflow
(`make verify`) already gated; this runs the same gates once more on the commit that becomes the release.
On the tag, `.github/workflows/release.yml` builds the zips, debs and container image with goreleaser. What each
artifact contains, and the traps, are in [docs/agents/releasing.md](docs/agents/releasing.md).
