# Build and release — CI and release process, goreleaser, deb, container image

How a new app ships. Copy the `Makefile`, `tools/`, `.github/workflows/{ci,weekly,release}.yml`, both `.goreleaser*.yaml`
files and `zarf/{packaging,docker}/`, and give your `go.mod` a `toolchain` line (`go mod edit -toolchain=go1.x.y`).
Then apply the renames in [README.md](README.md). The checks a change passes before it ships, and the files they
need, are in [quality-gates.md](quality-gates.md). Background:
[../agents/testing.md](../agents/testing.md) and [../agents/releasing.md](../agents/releasing.md).

## CI and release process

The path from a change to a published release:

1. **Open a PR.** The `ci` workflow runs `make verify` on it. Run `make verify` locally first: it is the same run.
2. **Merge.** Squash-merge once every check is green. The merge is not re-checked: `main` only receives
   merged PRs, so a green PR stands in for a green `main`. `weekly.yml` runs `make verify` on `main` once a week and
   after a Go dependency bump.
3. **Tag.** `make tag version="vX.Y.Z"` on an up-to-date `main` runs `make verify`, `make vuln` and `make ui-audit`, then creates
   and pushes an annotated tag on the commit it verified.
4. **Release.** The tag starts `release.yml`, which builds and publishes with goreleaser. It runs no tests,
   because the PRs that built this `main` already did, and `make tag` verified the tagged commit.

CI runs every check of a change once, on its PR, and `make tag` runs them again locally on the commit it tags. A green PR only
stands in for a green `main` while nothing reaches `main` without a PR, so set this up on the repo when you copy it:

- **Protect `main`**: no direct pushes, and require the `ci / verify` check before merging.
- **Require the branch to be up to date before merging**, or use a merge queue. Otherwise two PRs that each pass
  can break `main` together, and nothing notices until the next PR or the weekly run.
- Keep `make tag`'s guards. It refuses with a version outside `vX.Y.Z[-pre]` (because `release.yml` only fires on
  `v*.*.*` tags), off `main`, or with a dirty tree (untracked files included), in that order, the cheap checks
  first, and then runs `verify`, `vuln` and `ui-audit`, all before any tag is deleted or created. They are recipe lines, not prerequisites, which `make -j` could run in parallel. It
  reads HEAD's SHA into a target-specific `TAG_SHA :=` before `verify` starts and tags that SHA, so a commit made
  during a long `verify` is never tagged unverified. The dirty-tree guard, `check-git-clean`, fails when
  `git status --porcelain` prints anything, untracked files included, and lists the dirty files.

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
- `weekly.yml` (weekly, `workflow_dispatch`, and a push to `main` that changes `go.mod`, `go.sum`, `tools/go.mod` or
  `tools/go.sum`; never on PRs): four separate jobs, so GitHub's notification names the check that failed and nothing
  but `make verify` fills the PR caches. A push runs only `cache` and `vuln`. A failed run is reported by GitHub's
  default notification and opens no issue, so the workflow needs only `contents: read`.
  - `cache`: `make verify` on `main`, then saves the caches the PRs restore (below).
  - `vuln`: `make vuln` with the Go of the `toolchain` line of `go.mod`. `ui-audit`: `make ui-audit` with the Node of
    `webui/.nvmrc`. Not PR gates, because the vulnerability databases change over time and a gate must give a commit
    the same result every day. `make tag` runs both before every release, so a release never ships unscanned. A
    private repo that wants to hear of a CVE sooner than weekly can tighten the cron, for more billed minutes.
  - `fuzz`: `make fuzz`, 10s per fuzz target. Fuzzing is random, so it is no gate; the gate is the committed seed corpus
    in each package's `testdata/fuzz/`, which `make test` runs. It caches `$(go env GOCACHE)/fuzz` between runs, also
    after a failing run, so fuzzing resumes instead of restarting from the seeds, and on a failure uploads the new
    `testdata/fuzz` files as an artifact. A human commits that input with its fix.
- Every `run:` step of `ci.yml` that runs a check is a make target, with the same pinned tools as a local run, and
  no step uses a tool action (such as golangci-lint-action or gitleaks-action, which needs a paid license for an
  organisation) or an install step of its own, so CI and local cannot drift. Keep it that way: a tool version or a
  CI-only check written into a workflow drifts from the local one. Three steps that are not make targets run no check.
  One reads a pin through make: it echoes `make -s print-GOLANGCI_LINT_VERSION` into `GITHUB_OUTPUT` for the
  analysis cache key below. One touches the restored Go build cache (below). The last runs nothing: it registers
  the problem matcher `.github/golangci-lint-matcher.json` (`echo "::add-matcher::…"`) before `make verify`, so the
  `file:line:col: message (linter)` lines of `make lint` show as inline PR annotations.
- Every workflow pins each action `uses:` to a full commit SHA with its version in a comment (take the SHA from the
  action's own tag) and checks out with `persist-credentials: false`. `make lint-actions` enforces the SHA pin with
  zizmor, and fails a checkout that does not set `persist-credentials` (an explicit `true` passes, so the `false` is
  a convention that reviewers check, like the version comment). zizmor also fails an image (`docker://` in `uses:`,
  the image of `container:` or `services:`) with no tag or the `:latest` tag; any other tag, such as `postgres:16`,
  passes, so no image has to be pinned to a digest. None are used today. `make lint-actions` also checks the syntax
  and the `run:` shell with actionlint, so CI checks its own workflows through `make verify`.
- **Every job sets `timeout-minutes`**, well above its normal run time (`ci.yml`, `release.yml` and the `cache` job of
  `weekly.yml`: 20; the other `weekly.yml` jobs: 15), so a hung job
  is cut short instead of billing until GitHub's default of 6 hours. Set it on every job you add. No gate checks this;
  reviewers do.
- **A new push to a PR cancels the PR's `ci` run still going** (`concurrency` in `ci.yml`, one group per PR number,
  `cancel-in-progress: true`), so an outdated run does not bill to its end. Keep untrusted input, such as the branch
  name, out of the group. Never add this to `release.yml`: a cancelled release can stay half published. A workflow
  that does not run on PRs has no outdated PR run to cancel, so it needs none.
- **`main` writes the caches, PRs only restore them.** A PR can read its own caches and those of `main`, so a cache a
  PR saves helps no other PR. The `cache` job of `weekly.yml` saves the Go build and module caches and golangci-lint's
  analysis on `main`, weekly and at once after a Go toolchain or dependency bump, also when `make verify` failed.
  `ci.yml` restores them with `actions/cache/restore` and never saves, so a PR cannot poison what other PRs read. Keep:
  - One new key per run with a fixed prefix (`go-<os>-<go version>-<run id>`,
    `golangci-lint-<os>-<linter version>-<run id>`), matched by the prefix (`restore-keys`), so a PR gets the newest entry
    even when its `go.sum` differs. setup-go's own cache matches the exact `go.sum` only, so it is off
    (`cache: false`).
  - The same `path` list, in the same order, in the save and the restore. It is part of a cache's identity.
  - The restore before `make tools`, which downloads modules: unpacking over those read-only files fails.
  - The touch of `~/.cache/go-build` after the restore. Go deletes entries unused for 5 days, and a restored file keeps
    its saved time, so late in the week Go would drop most of the cache.
  - No restore in the `cache` job. Go never trims the module cache, so old modules would pile up.
  - No npm cache: the install takes seconds.
  - A golangci-lint bump does not start `weekly.yml`, so PRs run without the lint cache until its next run. Start it by
    hand (`workflow_dispatch` on `main`) to fill the caches sooner, and once after you copy the repo.
  - GitHub evicts a cache nobody read for 7 days, so after a quiet week a PR may run with cold caches, and the fuzz job
    may restart from the committed corpus. Neither is a failure.
- When the repo grows a second component (a desktop app, a website), add its checks to `make verify`
  ([quality-gates.md](quality-gates.md) → "Adding, changing or dropping a gate").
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
- **`GOAMD64` v1 and v3 on Linux and Windows, v2 and v3 on macOS**: v4 does not start on CPUs without AVX-512.
- **`-s -w` plus `-X <module>/app/metainfo.{Version,BuildTime,ShaVer}`** in every build. Update the path after
  renaming the module.

## On a private repo

reference-app is public, so its CI minutes are free. On a private repo every job counts against the plan's monthly
allowance and bills once that is used up, and a macOS runner costs far more than a Linux one. The defaults still work
there. These are the options you have, each with what it saves, what it gives up and why the template chose its default.
When you take one, update your own `docs/agents/` in the same change.

**`main` may be unprotected.** Branch protection and rulesets need a paid GitHub plan on a private repo, so on a free
plan you cannot enforce the "Protect `main`" rule above. Pay for the plan, or keep the rule by agreement: no direct
pushes, and merge only a green, up-to-date PR. That saves the plan, but nothing stops a mistake from reaching `main`,
and nothing notices it until the next PR, the weekly run or `make tag`.

Options for the release:

- **Drop the macOS builds** if nobody needs them. Saves the most expensive job by far; gives up the Mac downloads.
  The template keeps it on a macOS runner, which costs a public repo nothing. Delete the `darwin` job of `release.yml`
  and `.goreleaser-darwin.yaml`, and take both `darwin/*` entries out of `VULN_PLATFORMS` in the `Makefile`. Keep the
  `*_SHA256_darwin_*` pins there: `make tools` needs them on a developer's Mac. Then correct the comments in
  `release.yml`, `.goreleaser.yaml`, the `Makefile` and `app/metainfo/meta.go` that name the macOS job or
  `.goreleaser-darwin.yaml`.
- **Drop the Windows build** if nobody needs it. Saves build time in the `linux` job and one platform of each
  `make vuln`; gives up the Windows downloads. The template keeps it in the `linux` job: pure Go cross-compiles, so
  it needs no runner of its own. Delete the `windows` build of `.goreleaser.yaml` and take `windows/amd64` out of
  `VULN_PLATFORMS`. Then rename the `linux + windows` job in `release.yml`, and correct the comments there and in the
  `Makefile` that name Windows.
- **Drop the `GOAMD64` v3 builds.** Saves one build per operating system; gives up the binaries tuned for newer CPUs.
  The template adds v3 to the baseline because v2 gains little over v1, and v4 does not start on many consumer CPUs.
  First check which `.deb` your servers install, because the v3 build has its own.
  - Linux: delete the `linux-opt` build and its entry in the `ids` of `nfpms`. The container image does not use it.
  - Windows and macOS: take `v3` out of the build's `goamd64` list. On macOS, v2 stays as the amd64 build.

Options for the checks:

- **Run PRs without `-race`.** Saves part of `make test` on every PR; CI no longer finds a data race before the
  merge, only a local run or `make tag` does. The template keeps `-race` because the PR run is the same `make verify` as
  a local one, and the merge is not re-checked. This is an option, not a recommendation. Run
  `make verify GO_TEST_FLAGS=-shuffle=1` in `ci.yml` and in the `cache` job of `weekly.yml`: Go caches builds with and
  without `-race` separately, so the two must match.
- **Change the cron of `weekly.yml`.** A tighter one reports a new CVE sooner, but runs all four jobs more often. A
  looser one saves runs, but reports a CVE later, re-checks `main` less often and leaves more PRs with cold caches.
  The template runs weekly to keep the billed minutes low; `make tag` scans before every release either way.
- **Drop the `cache` job** if few PRs would use it: it pays off once about two PRs a week read the caches. Saves a full
  `make verify` a week and after each dependency bump; gives up warm caches on PRs and the weekly check of `main`,
  which matters more when `main` is unprotected. The template has it because a cache a PR saves helps no other PR.
  Delete the job, and in `ci.yml` the two restore steps, the step that touches the build cache and the one that reads
  the golangci-lint version, which have no other use.
- **Use a self-hosted runner** (`runs-on`) for a heavy suite. Saves GitHub's runner minutes; gives up a clean machine
  per run, and CI waits while yours is off. The template uses `ubuntu-latest`, which has the cgo and gcc that `-race`
  needs; on your own machine you maintain them. If it keeps its disk between runs, delete the same four cache steps of
  `ci.yml` as above: the Go caches are already there, and unpacking over the read-only files of `~/go/pkg/mod` fails.
  Then also drop the `cache` job of `weekly.yml` (see the option above), or keep it only as the weekly check of
  `main`, without its two save steps and the step that reads the golangci-lint version. Never use a self-hosted runner
  on a repo that may take PRs from forks: a PR runs its own code on your machine.

Keep these when you add checks or workflows:

- **One job, not one per check.** GitHub rounds up the billed time of every job, and each job repeats the checkout and
  the setup. Add a check to `make verify` instead of adding a job. This gives up a separate status per check on the
  PR, and checks running side by side.
- **`timeout-minutes` on every job, and the `concurrency` cancel of `ci.yml`** on every workflow that runs on PRs.
  Give each workflow its own prefix in `group` (`ci-` is the one of `ci.yml`): group names are shared by the whole
  repo, so two workflows with the same group cancel each other. The timeout and the cancel save the time of hung and
  outdated runs. They give up only the result of an outdated push, and you must raise a limit when a job outgrows it.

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
