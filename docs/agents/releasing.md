# Releasing — tags, goreleaser, packages, container image

Releases are built in CI by goreleaser when a `v*.*.*` tag is pushed. This doc covers the mechanics and the traps;
the gates a change must pass first are in [testing.md](testing.md).

    make tag version="v1.2.3"   # on main with a clean tree; runs make verify, make vuln and make ui-audit, then (re)creates and pushes the tag

- `make tag` runs its checks one after the other and stops at the first that fails: the version looks like `v1.2.3`
  (optionally `-rc.1`), you are on `main` (`check-branch`), the tree is clean (`check-git-clean`:
  `git status --porcelain` is empty, so untracked files block a tag too; it lists the dirty files), then
  **`make verify`** runs in full. The `ci` workflow ran `make verify` on every PR that built this `main` (not on the
  merge or on tags; the `weekly` workflow runs it on `main` once a week and after a Go dependency bump); `make tag` runs
  it once more on the exact commit it tags, which needs the local setup of `verify` (`make ui-prepare` once). It tags
  the commit HEAD was when `make tag` started, not a commit made while verify ran. Then **`make vuln`** (govulncheck)
  runs on it: a known vulnerability in code the module reaches, in a module or in the standard library of the Go of the
  `toolchain` line of `go.mod` (of its `go` line when `go.mod` has no `toolchain` line), stops the tag. That is the Go
  `release.yml` builds with, unless it is a `go` line without a patch number (see below), and `make vuln` runs that Go
  whatever Go you have installed, once per platform the release ships (`VULN_PLATFORMS` in the `Makefile`: linux/amd64,
  linux/arm64, windows/amd64, darwin/amd64, darwin/arm64), so the scan covers what the release ships. Keep
  `VULN_PLATFORMS` in sync with the builds of both `.goreleaser*.yaml` files when you add or drop a platform. It is not
  in `verify`, whose result must not change with the day's vulnerability database, and runs before any tag is deleted or
  created, so a new CVE never leaves the old tag deleted. It needs the network, as the push does; there is no switch to
  skip it: upgrade to the fixed version it names. The `fuzz` job of the `weekly` workflow is no release gate
  ([testing.md](testing.md), Fuzzing); its `vuln` job runs `make vuln` between releases, weekly and after a Go
  dependency bump. After `make vuln`, **`make ui-audit`** (`npm audit --omit=dev --audit-level=high`) stops the tag on a
  high or critical advisory for an npm package the UI ships; it is outside `verify` for the same reason, and the
  `ui-audit` job of the `weekly` workflow runs it between releases. `make tag` deletes and re-pushes an existing tag of
  the same name — never re-tag a version that has been published. Deleting a tag that does not exist is not an error,
  but `make tag` fails when the final push fails (network, auth, a protected tag): the remote tag may already be deleted
  by then, so fix the cause and run it again.
- Never tag or push on your own; releasing is the maintainer's call.

## What the tag publishes (`.github/workflows/release.yml`)

Both jobs run `make tools` and `make package-ui` first, then the goreleaser pinned by `GORELEASER_VERSION` in the
`Makefile` (`"$(make -s print-GORELEASER)" release --clean`), the same binary `make build` uses locally; the
workflow holds no goreleaser version of its own. Go comes from the `toolchain` line of `go.mod` (setup-go's
`go-version-file`), the Go `make vuln` scans. When `go.mod` has no `toolchain` line, both read its `go` line instead,
and agree only when it has a patch number: for `go 1.26` setup-go takes the newest 1.26.x cached on the runner, else
downloads the newest 1.26.x, while `make vuln` scans go1.26.0, so the release may ship a Go the scan did not cover.
Raise the `toolchain` line (`go mod edit -toolchain=go1.x.y`) to ship a standard library fix. Node comes from
`webui/.nvmrc`.

| Job | Config | Publishes |
|---|---|---|
| `linux + windows` | `.goreleaser.yaml` | the GitHub release; zips for linux (amd64 v1/v3, arm64) and windows (amd64 v1/v3); debs; `refapp-spa.zip`; the container image |
| `macos` | `.goreleaser-darwin.yaml` | darwin zips (amd64, arm64), appended to the same release |

- **Pure Go, `CGO_ENABLED=0` everywhere**: static binaries with no glibc floor, cross-compiled from any host. Adding
  a CGO dependency breaks this; pick a pure-Go alternative (as with `gormdb/sqlite`, not `gormdb/sqlitecgo`).
- **GOAMD64 v1 and v3 on Linux and Windows, v2 and v3 on macOS**: v1 runs on any x86-64 CPU; v4 would not start on
  CPUs without AVX-512.
- **Build metadata** goes in through `-ldflags -X .../app/metainfo.{Version,BuildTime,ShaVer}`; keep the import path
  in both goreleaser configs in step with the module path.
- **The embedded UI is whatever `app/spa/files/ui` holds at build time**, so every release path keeps the
  `package-ui → goreleaser` order ([web-ui.md](web-ui.md)).
- **Least privilege, no cache**: the workflow grants `permissions: {}` by default, and each job only the writes it
  needs (linux: `contents` + `packages`; macos: `contents`). setup-go and setup-node cache nothing (`cache: false`,
  `package-manager-cache: false`), so a release never restores a cache another run wrote (cache poisoning).
  `make lint-actions` (zizmor) fails on a setup-go or setup-node cache here, and, while the workflow has more than
  one job, on write permissions the jobs inherit from the workflow level. It does not check which writes each job
  grants itself; reviewers check those.
- **Every job sets `timeout-minutes`**, here 20 for each job, so a hung job does not hold a runner for GitHub's default
  of 6 hours. Set it on every job you add, well above its normal run time: a release cut halfway can stay half
  published. No gate checks this; reviewers do.
- **A release run is never cancelled by a newer one**: `ci.yml` cancels a PR's outdated run with `concurrency` and
  `cancel-in-progress`; never add that here, since a cancelled release can stay half published.

## Debian package (`zarf/packaging/`)

`/usr/bin/refapp`; `/etc/refapp/config.yaml` as a conffile (edits survive upgrades); a hardened systemd unit
(`refapp.service`) running as the `refapp` system user; the database under `/var/lib/refapp`. A purge keeps
`/var/lib/refapp`. Maintainer scripts: `preinstall.sh`, `postinstall.sh`, `preremove.sh`, `postremove.sh`.

## Container image (`zarf/docker/`)

`ghcr.io/go-bumbu/refapp`, linux/amd64 + arm64: Alpine plus the prebuilt binary (not built inside the image), uid
1000, the database in the `/var/lib/refapp` volume, listening on `0.0.0.0:8080`. `MAJOR.MINOR` and `latest` only
move on non-prerelease tags. The first push creates a **private** package; making it public is a one-time step in
the package settings.

## License

The license text ships in every release archive, in the deb (`/usr/share/doc/refapp/LICENSE`) and as the image's
`org.opencontainers.image.licenses` annotation. Changing the license means changing all three.

## Try it locally

    make build      # current OS/arch into dist/, UI included, with the pinned goreleaser of bin/; always a snapshot version
    make tools package-ui && "$(make -s print-GORELEASER)" release --snapshot --clean  # the whole release, nothing published
