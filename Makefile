COMMIT_SHA_SHORT ?= $(shell git rev-parse --short=12 HEAD)
PWD_DIR := ${CURDIR}

#==========================================================================================
#  Tool versions: the one place local make and CI read them from (CI through `make print-VAR`)
#==========================================================================================
# Release binaries: `make tools` (or the first target that needs one) downloads them into TOOLS_BIN, the version in the
# file name, and checks them against the release's checksums. Bump a version here and the next run fetches it.
GOLANGCI_LINT_VERSION := v2.13.2
GORELEASER_VERSION := v2.20.5
# shellcheck publishes no checksums file, so its sha256 per platform is pinned here: update them with the version, from
# the sha256 digest GitHub lists for each release asset (gh release view --repo koalaman/shellcheck <version> --json
# assets), checked against a download of your own.
SHELLCHECK_VERSION := v0.12.0
SHELLCHECK_SHA256_linux_amd64 := 11b3672390576d2dc9d7172d52d51a90f917100b07e0f840a1a96bcc6bc9294e
SHELLCHECK_SHA256_linux_arm64 := 67c620344c90f87fe229844d537bc45499c9e6bb93efeb136d0ccf05b6f51aed
SHELLCHECK_SHA256_darwin_amd64 := 5d7d970bb3b1f4bbc085bb832931732628969873df9e13678cd0204ab540fc65
SHELLCHECK_SHA256_darwin_arm64 := c014f7e5f766d68c9ce6f2cd322f8c2b7e531dc7ad7f008b30ec76b6d606a307
# typos publishes no checksums file either: its sha256 per platform is pinned the same way (--repo crate-ci/typos).
TYPOS_VERSION := v1.53.0
TYPOS_SHA256_linux_amd64 := e9f7ad767336661a22b4977e929bdb8fef3d3d1ddb630e0cace651058e762681
TYPOS_SHA256_linux_arm64 := 836dc050ba38f728ec8ed35ecb6d47d2959a8a6a9f22003c2dac0e08e605f7e6
TYPOS_SHA256_darwin_amd64 := 5324d78ad8e0ee0579e515fdfb473c5730b5c76ebbc3da99832f5c48bd08e3b2
TYPOS_SHA256_darwin_arm64 := a4877e9ec7062dcd4115a65184c31452dbdc59f06e42c81e13a2230710d92717
# zizmor publishes no checksums file either: its sha256 per platform is pinned the same way (--repo zizmorcore/zizmor).
ZIZMOR_VERSION := v1.33.1
ZIZMOR_SHA256_linux_amd64 := 3e6a301c7a820a2501915f5a9de8c0486da82bdec7965f068477538a98743d43
ZIZMOR_SHA256_linux_arm64 := aa487c792a7cbbe86e4f8dccd3b66de33b3b51813c090aaa0842d7ea08a3fc35
ZIZMOR_SHA256_darwin_amd64 := 8b609d38243c6dd6ddd29bf93d02d886eb507383fe4735b1cde73e66e4de4f29
ZIZMOR_SHA256_darwin_arm64 := 68516d45723aac36e9c87c47d56e8418009fcb919c6ceb44514d85b9d0c1c011
# spectral runs through npx, which fetches this exact version.
SPECTRAL_VERSION := 6.15.0

# Go tools pinned in tools/go.mod, a separate module so the main go.mod gets no tool dependencies. -modfile reads the
# tool versions from tools/go.mod but keeps the repo root as the working directory, so relative paths still work.
# Change the tools with `go -C tools get -tool <module>@<version>` and `go -C tools mod tidy`, never with -modfile from
# the root: with -modfile the module root stays the repo root, so tidy and get would act on the main module's packages.
GO_TOOL := go tool -modfile=tools/go.mod

# Where and for which platform `make tools` downloads. Override TOOLS_OS and TOOLS_ARCH together with another TOOLS_BIN
# to fetch for another platform (TOOLS_OS=darwin TOOLS_ARCH=arm64 TOOLS_BIN=/tmp/darwin-tools make tools).
TOOLS_BIN ?= $(CURDIR)/bin
TOOLS_OS ?= $(shell uname -s | tr '[:upper:]' '[:lower:]')
TOOLS_ARCH ?= $(shell uname -m | sed -e 's/^x86_64$$/amd64/' -e 's/^aarch64$$/arm64/')
SHA256 ?= $(shell command -v sha256sum >/dev/null 2>&1 && echo sha256sum || echo 'shasum -a 256')

GOLANGCI_LINT := $(TOOLS_BIN)/golangci-lint-$(GOLANGCI_LINT_VERSION)
GORELEASER := $(TOOLS_BIN)/goreleaser-$(GORELEASER_VERSION)
# goreleaser names its archives goreleaser_<Os>_<arch> with Darwin/Linux and x86_64.
GORELEASER_OS = $(patsubst darwin,Darwin,$(patsubst linux,Linux,$(TOOLS_OS)))
GORELEASER_ARCH = $(patsubst amd64,x86_64,$(TOOLS_ARCH))
SHELLCHECK := $(TOOLS_BIN)/shellcheck-$(SHELLCHECK_VERSION)
# shellcheck names its archives shellcheck-<version>.<os>.<arch> with x86_64 and aarch64.
SHELLCHECK_ARCH = $(patsubst arm64,aarch64,$(patsubst amd64,x86_64,$(TOOLS_ARCH)))
TYPOS := $(TOOLS_BIN)/typos-$(TYPOS_VERSION)
# typos names its archives typos-<version>-<target> with Rust target triples (static musl builds on linux).
TYPOS_TARGET = $(patsubst arm64,aarch64,$(patsubst amd64,x86_64,$(TOOLS_ARCH)))-$(patsubst darwin,apple-darwin,$(patsubst linux,unknown-linux-musl,$(TOOLS_OS)))
ZIZMOR := $(TOOLS_BIN)/zizmor-$(ZIZMOR_VERSION)
# zizmor names its archives zizmor-<target> with Rust target triples (glibc builds on linux), no version in the name.
ZIZMOR_TARGET = $(patsubst arm64,aarch64,$(patsubst amd64,x86_64,$(TOOLS_ARCH)))-$(patsubst darwin,apple-darwin,$(patsubst linux,unknown-linux-gnu,$(TOOLS_OS)))

default: help

#==========================================================================================
##@ Testing
#==========================================================================================
# Cover profile written by `make test` and read by `make coverage`, so verify runs the suite once.
COVER_PROFILE ?= coverage.out
# Test order seed: a fixed seed makes every run use the same order, so an order-dependent test fails every time, not
# by chance. TEST_SHUFFLE=on picks a random seed (printed as -test.shuffle) to explore other orders locally.
TEST_SHUFFLE ?= 1
# -race needs cgo (CGO_ENABLED=1 and a C compiler); -covermode=atomic is the mode -race requires.
GO_TEST_FLAGS := -race -shuffle=$(TEST_SHUFFLE)

test: ## run fast go tests with -race and -shuffle, writing the cover profile the coverage gate reads
	@rm -f $(COVER_PROFILE)
	@go test ./... $(GO_TEST_FLAGS) -covermode=atomic -coverprofile=$(COVER_PROFILE)

test-alldbs: ## run go tests on every database, Postgres included (needs docker)
	@TESTDBS_ALL=1 go test ./... $(GO_TEST_FLAGS) -covermode=atomic -cover

# golangci-lint (https://github.com/golangci/golangci-lint) is the pinned release binary of bin/, fetched on first use.
lint: $(GOLANGCI_LINT) ## run go linter (formatting included: gofumpt and gci, see .golangci.yaml)
	@$(GOLANGCI_LINT) run

# The fix for the formatting issues of `make lint`: it rewrites the files with the formatters of .golangci.yaml. Not part
# of verify, which only checks.
.PHONY: fmt
fmt: $(GOLANGCI_LINT) ## format the go code in place (gofumpt and gci, the formatters of .golangci.yaml)
	@$(GOLANGCI_LINT) fmt

# shellcheck (https://github.com/koalaman/shellcheck) is the pinned release binary of bin/, fetched on first use. It
# checks the committed *.sh files only: the shell of workflow run: blocks is left to actionlint (`make lint-actions`,
# which runs this same shellcheck on them), and Makefile recipes are not checked. The list is read first, so a failing
# git ls-files fails the target instead of checking nothing; one path per line (core.quotePath=false keeps non-ASCII
# names as is).
.PHONY: lint-sh
lint-sh: $(SHELLCHECK) ## run shellcheck on every committed shell script
	@list=$$(git -c core.quotePath=false ls-files '*.sh') || exit 1; \
	if [ -n "$$list" ]; then printf '%s\n' "$$list" | tr '\n' '\0' | xargs -0 $(SHELLCHECK); fi
	@echo "✅ shellcheck found no issues"

# The GitHub workflows of .github/workflows. actionlint (https://github.com/rhysd/actionlint), pinned in tools/go.mod,
# checks their syntax and expressions, with no file arguments every workflow of .github/workflows; it runs the shell
# of run: blocks through the pinned shellcheck of bin/ (-shellcheck) and has no pyflakes (-pyflakes=, the workflows
# hold no python), so nothing on PATH changes its result. zizmor (https://github.com/zizmorcore/zizmor) is the pinned
# release binary of bin/: it audits them for security issues such as an action uses: pinned to a tag instead of a
# commit SHA, an image (docker:// uses:, a container: or services: image) with no tag or the :latest tag (any other
# tag passes, so no image has to be pinned to a digest; none are used today), a checkout that does not set
# persist-credentials (an explicit true passes), workflow-level write permissions that a job of a multi-job workflow
# inherits (it sets no permissions: of its own), or a cache in a release. --offline makes no GitHub API call, so the
# result depends on the files alone. Both run, then the target fails if either found an issue.
.PHONY: lint-actions
lint-actions: $(SHELLCHECK) $(ZIZMOR) ## check the GitHub workflows with actionlint and zizmor
	@fail=0; \
	$(GO_TOOL) actionlint -shellcheck=$(SHELLCHECK) -pyflakes= || { echo "❌ actionlint found issues"; fail=1; }; \
	$(ZIZMOR) --offline .github/workflows || { echo "❌ zizmor found issues"; fail=1; }; \
	if [ $$fail -ne 0 ]; then exit 1; fi; \
	echo "✅ actionlint and zizmor found no issues"

# typos (https://github.com/crate-ci/typos) is the pinned release binary of bin/, fetched on first use. It walks the
# repo like git (ignored files skipped, dotfiles included) and checks docs, comments, strings and identifiers; the
# exclusions and allowed words are in _typos.toml.
.PHONY: spell
spell: $(TYPOS) ## check docs and code for typos (allowed words and exclusions in _typos.toml)
	@$(TYPOS)
	@echo "✅ typos found no typos"

# gitleaks (https://github.com/gitleaks/gitleaks) is pinned in tools/go.mod. `gitleaks dir` scans the files of the
# working tree, untracked ones included, so a new file is caught before it is committed. Its config,
# .gitleaks-worktree.toml, extends the strict .gitleaks.toml with an allowlist of the gitignored build, dependency and
# local data paths, which only a working tree scan reads. --redact keeps a found secret out of the output, which a CI
# log would publish.
.PHONY: secrets
secrets: ## scan the working tree, untracked files included, for committed secrets with gitleaks (.gitleaks-worktree.toml)
	@$(GO_TOOL) gitleaks dir . --config=.gitleaks-worktree.toml --no-banner --redact --verbose
	@echo "✅ gitleaks found no secrets in the working tree"

# The commits BASE..HEAD, so a secret added and removed again inside a branch fails too: `make secrets` no longer sees
# it in the working tree. CI runs it with BASE=HEAD^1: on a pull request it checks out the PR's merge commit, whose
# first parent is the tip of the branch the PR merges into, so the range is the PR's own commits plus that merge
# commit, never a commit of the base branch. It needs the history of the range (CI checks out with fetch-depth: 0): a
# BASE that is not a local commit fails instead of scanning nothing.
# --remerge-diff (git 2.36+) shows a merge commit as its change against git's own automatic merge, so a secret added
# while resolving a conflict is scanned too; a clean merge shows nothing.
# It uses the strict .gitleaks.toml, not the worktree allowlist: a gitignored path that `git add -f` forces into a
# commit is scanned like any other file.
.PHONY: secrets-range
secrets-range: ## scan the commits BASE..HEAD for secrets with gitleaks (BASE=<commit>; CI: HEAD^1 of the PR merge commit)
	@if [ -z "$(BASE)" ]; then echo "❌ BASE is not set: make secrets-range BASE=<commit>"; exit 1; fi
	@git rev-parse --quiet --verify "$(BASE)^{commit}" >/dev/null || { echo "❌ BASE $(BASE) is not a local commit"; exit 1; }
	@$(GO_TOOL) gitleaks git . --config=.gitleaks.toml --no-banner --redact --verbose --log-opts="--remerge-diff $(BASE)..HEAD"
	@echo "✅ gitleaks found no secrets in the commits $(BASE)..HEAD"

# The platforms the release ships, as GOOS/GOARCH, which make vuln scans one by one. Keep this list in sync with the
# goos/goarch of the builds of both .goreleaser.yaml (linux, windows) and .goreleaser-darwin.yaml (darwin).
VULN_PLATFORMS := linux/amd64 linux/arm64 windows/amd64 darwin/amd64 darwin/arm64

# govulncheck (https://go.dev/doc/security/vuln) is pinned in tools/go.mod. It checks ./... against the Go vulnerability
# database and fails only on a vulnerability the code can reach through its call graph, in a module or in the standard
# library of the Go it finds on PATH; one in a package the code never calls is only counted. It scans the code once
# per platform of VULN_PLATFORMS, as the release builds it (CGO_ENABLED=0), since a file or a vulnerability can be
# limited to one GOOS or GOARCH. The Go is the toolchain line of go.mod, the Go CI and release.yml build with, whatever
# Go is installed: the line is read with `go mod edit -json`. A go.mod without one scans go<go line> instead, the Go
# CI and release.yml build with then when the line has a patch number: go mod tidy drops a toolchain line equal to the
# go line (one left there makes govulncheck fail with "updates to go.mod needed"), so the line goes away once the go
# line rises to the patched release. A go line without a patch number, such as 1.26, scans its first release,
# go1.26.0: go1.26 names a language version, not a toolchain the go command can download. setup-go takes the newest
# 1.26.x for it instead, so CI and the scan then run different Go. A go.mod with neither line fails instead of
# scanning the local Go. `go env GOROOT` with GOTOOLCHAIN set to that Go gives its root (the go command downloads it
# when it is not the local one), and its bin/ goes first on PATH with GOTOOLCHAIN=local, so the go commands
# govulncheck runs are that Go and no other. GOROOT is set to that root too: a GOROOT exported by the shell would make
# that go command load the standard library of another Go, and every scan fail with "errors with the provided package
# patterns". govulncheck itself is built once for the host (`go tool -n` prints the binary's path): GOOS set for
# `go tool` would build a binary for the target, which the host cannot run. Every platform is scanned, then the target
# fails naming each one that failed. Not part of verify: the database changes over time, so the same commit can pass
# today and fail tomorrow. .github/workflows/vuln.yml runs it daily, and make tag runs it before it changes any tag. It
# needs the network to read the database.
.PHONY: vuln
vuln: ## report vulnerabilities the code reaches with govulncheck, per release platform, on go.mod's Go (not in verify)
	@mod_json=$$(go mod edit -json) || exit 1; \
	toolchain=$$(printf '%s\n' "$$mod_json" | awk -F'"' '$$2 == "Toolchain" { print $$4 }'); \
	toolchain_from="the toolchain line of go.mod"; \
	if [ -z "$$toolchain" ]; then \
		go_line=$$(printf '%s\n' "$$mod_json" | awk -F'"' '$$2 == "Go" { print $$4 }'); \
		if [ -z "$$go_line" ]; then \
			echo "❌ go.mod has neither a toolchain line nor a go line:" \
				"add the Go the release builds with (go mod edit -toolchain=go1.x.y)"; \
			exit 1; \
		fi; \
		case $$go_line in *[!0-9.]* | *.*.*) ;; *.*) go_line=$$go_line.0 ;; esac; \
		toolchain=go$$go_line; \
		toolchain_from="the go line of go.mod, which has no toolchain line"; \
	fi; \
	goroot=$$(GOTOOLCHAIN=$$toolchain go env GOROOT) || exit 1; \
	govulncheck=$$(GOTOOLCHAIN=$$toolchain $(GO_TOOL) -n govulncheck) || exit 1; \
	failed=; \
	for platform in $(VULN_PLATFORMS); do \
		echo "govulncheck on $$platform with $$toolchain, $$toolchain_from"; \
		PATH="$$goroot/bin:$$PATH" GOROOT="$$goroot" GOTOOLCHAIN=local \
			GOOS=$${platform%/*} GOARCH=$${platform#*/} CGO_ENABLED=0 \
			"$$govulncheck" -show version ./... || failed="$$failed $$platform"; \
	done; \
	if [ -n "$$failed" ]; then \
		echo "❌ govulncheck found reachable vulnerabilities, or failed, on:$$failed"; \
		exit 1; \
	fi; \
	echo "✅ govulncheck found no reachable vulnerabilities on $(VULN_PLATFORMS)"

benchmark: ## run go benchmarks
	@go test -run=^$$ -bench=. ./...

# Time per fuzz target. Fuzzing is random, so it is not part of verify: the gate is the committed corpus in each
# package's testdata/fuzz/<FuzzX>/, which `make test` runs as plain tests. go test -fuzz takes one package and one
# target per run, so this lists the targets per package (`go test -list` prints a package's names, then its "ok" line),
# runs each, and fails at the end if any failed. A failing input is written to <pkg>/testdata/fuzz/<FuzzX>/: commit it
# with its fix.
FUZZTIME ?= 10s
.PHONY: fuzz
fuzz: ## run every fuzz target for FUZZTIME each (random, not part of verify)
	@list=$$(go test -list '^Fuzz' ./...) || { echo "$$list"; exit 1; }; \
	set -- $$(printf '%s\n' "$$list" | awk '/^Fuzz/ { names[n++] = $$1; next } $$1 == "ok" { for (i = 0; i < n; i++) print $$2, names[i]; n = 0 }'); \
	if [ $$# -eq 0 ]; then echo "❌ no fuzz targets found"; exit 1; fi; \
	fail=0; \
	while [ $$# -gt 0 ]; do \
		echo "==================== fuzz $$2 in $$1 ===================="; \
		go test "$$1" -run='^$$' -fuzz="^$$2$$" -fuzztime=$(FUZZTIME) || fail=1; \
		shift 2; \
	done; \
	if [ $$fail -ne 0 ]; then \
		echo "❌ fuzz found failing inputs (see above)"; \
		exit 1; \
	fi; \
	echo "✅ fuzz passed"

spec-lint: ## lint the OpenAPI spec against .spectral.yaml (needs node/npx)
	@npx -y @stoplight/spectral-cli@$(SPECTRAL_VERSION) lint docs/openapi/api-v0.yaml --ruleset .spectral.yaml --fail-severity=warn

# One license policy for both ecosystems, zarf/allowedLicenses.json. The Go modules, indirect ones included, through
# go-licence-detector (https://github.com/elastic/go-licence-detector, pinned in tools/go.mod), which reads its
# "allowlist" and "maybelist". The production npm tree of the web UI through webui/scripts/license-check.mjs
# (license-checker-rseidelsohn, pinned in webui/package-lock.json), which reads the same lists plus "npmOverrides"; it
# reads webui/node_modules, so run make ui-prepare first. Both run, then the target fails if either found a license
# off the list.
license-check: ## check the licenses of the Go modules and the web UI's npm dependencies against zarf/allowedLicenses.json
	@fail=0; \
	go list -m -mod=readonly -json all | $(GO_TOOL) go-licence-detector -includeIndirect -rules zarf/allowedLicenses.json \
		|| { echo "❌ go-licence-detector found a Go module license off zarf/allowedLicenses.json"; fail=1; }; \
	(cd webui && npm run -s license-check) || fail=1; \
	if [ $$fail -ne 0 ]; then exit 1; fi; \
	echo "✅ every Go module and npm production package has an allowed license"

# go mod verify skips modules that are not in the module cache, so download them first (a cold CI cache would check nothing).
.PHONY: mod-verify
mod-verify: ## check the downloaded modules match go.sum
	@go mod download
	@go mod verify

# go mod tidy -diff changes nothing: it prints the diff tidy would make and exits 1 when there is one. tools/go.mod is a
# module of its own, so it is checked with go -C tools, never with -modfile from the root (that would tidy the main
# module's packages). Both are checked, then the target fails if either is not tidy.
.PHONY: tidy-check
tidy-check: ## check go.mod/go.sum and tools/go.mod/go.sum are tidy (go mod tidy -diff)
	@fail=0; \
	go mod tidy -diff || { echo "❌ go.mod/go.sum are not tidy: run go mod tidy"; fail=1; }; \
	go -C tools mod tidy -diff || { echo "❌ tools/go.mod/go.sum are not tidy: run go -C tools mod tidy"; fail=1; }; \
	if [ $$fail -ne 0 ]; then exit 1; fi; \
	echo "✅ go.mod and tools/go.mod are tidy"

# Highest go line go.mod may have. `go get` raises it silently when a dependency needs a newer Go, and every consumer of
# the module inherits it as their minimum; raise GO_FLOOR on purpose, not by accident. It reads the go line with
# `go mod edit -json`, which only parses go.mod: `go list -m` refuses a go line above the local Go under
# GOTOOLCHAIN=local, and would fail with its own error before this check could print one. A go.mod without a go line
# fails too: the empty version would sort below GO_FLOOR and pass.
GO_FLOOR ?= 1.26.0
.PHONY: go-floor-check
go-floor-check: ## check the go line of go.mod is not above GO_FLOOR
	@mod_json=$$(go mod edit -json) && \
	go_line=$$(printf '%s\n' "$$mod_json" | awk -F'"' '$$2 == "Go" { print $$4 }') && \
	if [ -z "$$go_line" ]; then \
		echo "❌ go.mod has no go line: add one at or below GO_FLOOR $(GO_FLOOR)"; \
		exit 1; \
	fi && \
	highest=$$(printf '%s\n%s\n' "$(GO_FLOOR)" "$$go_line" | sort -V | tail -n 1) && \
	if [ "$$go_line" != "$(GO_FLOOR)" ] && [ "$$highest" = "$$go_line" ]; then \
		echo "❌ go.mod go line $$go_line is above GO_FLOOR $(GO_FLOOR): lower it, or raise GO_FLOOR on purpose"; \
		exit 1; \
	fi && \
	echo "✅ go.mod go line $$go_line is not above GO_FLOOR $(GO_FLOOR)"

# go-test-coverage (https://github.com/vladopajic/go-test-coverage) is pinned in tools/go.mod. It reads the profile of
# `make test` (no test run of its own) and gates it with the thresholds and exclusions of COVERAGE_CONFIG.
COVERAGE_CONFIG ?= .testcoverage.yml
.PHONY: coverage
coverage: ## gate per-package and total coverage (thresholds in .testcoverage.yml) on the cover profile of `make test`
	@if [ ! -f $(COVER_PROFILE) ]; then \
		echo "❌ $(COVER_PROFILE) not found: run make test first"; \
		exit 1; \
	fi
	@$(GO_TOOL) go-test-coverage --config=$(COVERAGE_CONFIG) --profile=$(COVER_PROFILE)

# The web UI gates. Each reads webui/node_modules, so run make ui-prepare first; the npm tools (ESLint, Prettier,
# vue-tsc, Vitest) are pinned by webui/package-lock.json.
ui-lint: ## run ESLint on the web UI (webui/eslint.config.js); a warning fails it too
	@cd webui && npm run -s lint
	@echo "✅ eslint found no issues"

ui-fmt-check: ## check the web UI is formatted with prettier (make -C webui fmt fixes it)
	@cd webui && npm run -s format:check

ui-type-check: ## check the web UI types with vue-tsc
	@cd webui && npm run -s type-check
	@echo "✅ vue-tsc found no type errors"

ui-test: ## run the web UI unit tests
	@cd webui && npm test

ui-coverage: ## run the web UI unit tests and gate on the coverage thresholds of webui/vitest.config.ts (report in webui/coverage/)
	@cd webui && npm run -s test:coverage

# npm audit of the dependencies the release ships (--omit=dev), failing at high severity. The advisory database changes
# over time, so the same commit can pass today and fail tomorrow: not in verify, but run daily by
# .github/workflows/vuln.yml and by make tag before it changes any tag, like make vuln for the Go side.
ui-audit: ## report known vulnerabilities of the web UI's production npm dependencies with npm audit (not in verify)
	@cd webui && npm audit --omit=dev --audit-level=high
	@echo "✅ npm audit found no high or critical vulnerabilities"

# The gates of `make check`, the fast run of the pre-commit hook (lefthook.yml): tidy go.mods, lint (formatting
# included, so no fmt step of its own), the tests with -race, and the web UI's lint, format check, type check and
# tests. The gates of `make verify`, the full run of CI and `make tag`: the check gates plus every other gate. verify
# does not call check: one list each, so the tests run once. coverage reads the cover profile of test, so it comes
# after it; ui-coverage runs the web UI tests itself, so verify has no ui-test.
GO_CHECK_TARGETS := tidy-check lint test
UI_STATIC_TARGETS := ui-lint ui-fmt-check ui-type-check
CHECK_TARGETS := $(GO_CHECK_TARGETS) $(UI_STATIC_TARGETS) ui-test
VERIFY_TARGETS := mod-verify go-floor-check $(GO_CHECK_TARGETS) license-check lint-sh lint-actions spell secrets coverage spec-lint $(UI_STATIC_TARGETS) ui-coverage ui-build

# run-gates: run every make target of the list 1 in order, then fail if any failed, so one run reports every failure.
# 2 names the run in the result line. The + runs the loop under make -n too, as a recipe line naming $(MAKE) runs, so
# make -n lists the commands of every gate.
define run-gates
@+fail=0; \
for target in $(1); do \
	echo "==================== make $$target ===================="; \
	$(MAKE) --no-print-directory $$target || fail=1; \
done; \
if [ $$fail -ne 0 ]; then \
	echo "❌ $(2) failed (see above)"; \
	exit 1; \
fi; \
echo "✅ $(2) passed"
endef

.PHONY: check
check: ## run the fast gates (tidy-check, lint, test with -race, the web UI lint, format, type and test gates) of the pre-commit hook; runs every one and fails if any fail
	$(call run-gates,$(CHECK_TARGETS),check)

.PHONY: verify
verify: ## run all checks (CI and make tag run it); runs every check and fails if any fail
	$(call run-gates,$(VERIFY_TARGETS),verify)

cover-report: ## generate a coverage report
	go test -covermode=count -coverpkg=./... -coverprofile cover.out  ./...
	go tool cover -html cover.out -o cover.html
	open cover.html

#==========================================================================================
##@ Running
#==========================================================================================
# Local data of `make run`: the SQLite dir of zarf/config.yaml (db, -wal, -shm) and
# the marker telling the demo data was added to it. `make clean` deletes it all.
RUN_DATA_DIR := zarf/appData/sqlite
DEMO_DATA_MARKER := $(RUN_DATA_DIR)/.demo-data

# Auth method of `make run`. "proxy" by default: `make ui-dev` plays the auth proxy and signs you in as the user of the
# demo data, and API keys are on. RUN_AUTH=none opens :8081 to anyone as that user, with no proxy in front.
RUN_AUTH ?= proxy

run: ## start the GO service in auth proxy mode for `make ui-dev` (RUN_AUTH=none: no proxy), adding demo data on the first run
	@if [ ! -f $(DEMO_DATA_MARKER) ]; then \
		go run main.go seed -c zarf/config.yaml && touch $(DEMO_DATA_MARKER); \
	fi
	@REFAPP_AUTH_METHOD=$(RUN_AUTH) REFAPP_ENV_LOGLEVEL="debug" go run main.go start -c zarf/config.yaml

run-ui: package-ui ## build the web UI, then start the GO service with it embedded, open on :8081 (auth none)
	@$(MAKE) --no-print-directory run RUN_AUTH=none

#==========================================================================================
##@ Web UI
#==========================================================================================
ui-prepare: ## install the web UI dependencies
	@cd webui && npm ci

# Writes only webui/dist (gitignored); package-ui copies that into app/spa/files/ui. No npm ci: run `make ui-prepare`
# first, so verify neither reinstalls node_modules nor touches the embedded UI.
.PHONY: ui-build
ui-build: ## build the web UI production bundle into webui/dist, to catch a broken build (needs make ui-prepare)
	@cd webui && npm run build

ui-dev: ## run the web UI dev server with hot reload, playing the auth proxy of `make run` (DEV_USER, DEV_TENANT)
	@cd webui && npm run dev

package-ui: ## build the web UI and copy it into app/spa/files/ui for embedding
	@cd webui && npm ci && npm run build
	@rm -rf app/spa/files/ui
	@mkdir -p app/spa/files/ui
	@cp -r webui/dist/. app/spa/files/ui/
	@touch app/spa/files/ui/.gitkeep


#==========================================================================================
##@ Building
#==========================================================================================

# A local build only, so always a snapshot (the version template of `snapshot:` in .goreleaser.yaml), on any commit,
# tagged or not: --auto-snapshot would turn it on only for a dirty tree, and package-ui writes gitignored files only,
# so on a clean commit with no tag goreleaser would fail, since the last tag was not made against it. Releases run
# `release --clean` in release.yml, never this target.
build: package-ui $(GORELEASER) ## use goreleaser to build a snapshot for the current OS/Arch, web UI included
	@$(GORELEASER) build --snapshot --clean --single-target

#==========================================================================================
##@ Tools
#==========================================================================================
# fetch-release: download a release archive, check its sha256, and install one binary from it. Arguments: 1 release
# download URL, 2 archive name, 3 the expected sha256: the name of the release's checksums file ("<sha256>  <file>"
# lines), or sha256:<hex> pinned in this Makefile for a release that publishes none, 4 path of the binary in the
# archive, 5 target file. tar -xf detects the compression (.tar.gz, .tar.xz). The binary is copied next to the target
# and renamed onto it, so an interrupted run never leaves a half-written tool behind. A checksums file comes from the
# same release as the archive: it catches a corrupt download, not a compromised release; a pinned sha256 catches both.
define fetch-release
@case "$(TOOLS_OS)/$(TOOLS_ARCH)" in \
	linux/amd64|linux/arm64|darwin/amd64|darwin/arm64) ;; \
	*) echo "❌ no pinned $(notdir $(5)) for $(TOOLS_OS)/$(TOOLS_ARCH): only linux and darwin on amd64 and arm64"; exit 1 ;; \
esac; \
tmp=$$(mktemp -d) && trap 'rm -rf "$$tmp"' EXIT && \
echo "downloading $(1)/$(2)" && \
curl -fsSL --retry 3 -o "$$tmp/$(2)" "$(1)/$(2)" && \
case "$(3)" in \
	sha256:*) want="$(3)"; want="$${want#sha256:}" ;; \
	*) curl -fsSL --retry 3 -o "$$tmp/checksums" "$(1)/$(3)" && \
		want=$$(awk -v f="$(2)" '$$2 == f || $$2 == "*" f { print $$1 }' "$$tmp/checksums") ;; \
esac && \
got=$$($(SHA256) "$$tmp/$(2)" | awk '{ print $$1 }') && \
if [ -z "$$want" ] || [ "$$want" != "$$got" ]; then \
	echo "❌ checksum mismatch for $(2): want '$$want', got '$$got'"; \
	exit 1; \
fi && \
tar -xf "$$tmp/$(2)" -C "$$tmp" "$(4)" && \
chmod +x "$$tmp/$(4)" && \
mkdir -p "$(dir $(5))" && \
cp "$$tmp/$(4)" "$(5).partial" && \
mv -f "$(5).partial" "$(5)" && \
echo "✅ $(5)"
endef

$(GOLANGCI_LINT):
	$(call fetch-release,https://github.com/golangci/golangci-lint/releases/download/$(GOLANGCI_LINT_VERSION),golangci-lint-$(GOLANGCI_LINT_VERSION:v%=%)-$(TOOLS_OS)-$(TOOLS_ARCH).tar.gz,golangci-lint-$(GOLANGCI_LINT_VERSION:v%=%)-checksums.txt,golangci-lint-$(GOLANGCI_LINT_VERSION:v%=%)-$(TOOLS_OS)-$(TOOLS_ARCH)/golangci-lint,$@)

$(GORELEASER):
	$(call fetch-release,https://github.com/goreleaser/goreleaser/releases/download/$(GORELEASER_VERSION),goreleaser_$(GORELEASER_OS)_$(GORELEASER_ARCH).tar.gz,checksums.txt,goreleaser,$@)

$(SHELLCHECK):
	$(call fetch-release,https://github.com/koalaman/shellcheck/releases/download/$(SHELLCHECK_VERSION),shellcheck-$(SHELLCHECK_VERSION).$(TOOLS_OS).$(SHELLCHECK_ARCH).tar.gz,sha256:$(SHELLCHECK_SHA256_$(TOOLS_OS)_$(TOOLS_ARCH)),shellcheck-$(SHELLCHECK_VERSION)/shellcheck,$@)

$(TYPOS):
	$(call fetch-release,https://github.com/crate-ci/typos/releases/download/$(TYPOS_VERSION),typos-$(TYPOS_VERSION)-$(TYPOS_TARGET).tar.gz,sha256:$(TYPOS_SHA256_$(TOOLS_OS)_$(TOOLS_ARCH)),./typos,$@)

$(ZIZMOR):
	$(call fetch-release,https://github.com/zizmorcore/zizmor/releases/download/$(ZIZMOR_VERSION),zizmor-$(ZIZMOR_TARGET).tar.gz,sha256:$(ZIZMOR_SHA256_$(TOOLS_OS)_$(TOOLS_ARCH)),zizmor,$@)

# lefthook (https://github.com/evilmartians/lefthook) is pinned in tools/go.mod and configured in lefthook.yml: its
# pre-commit hook runs `make check`. Plain `lefthook install`: it refuses when git's core.hooksPath is set (a global
# hooks dir, say), and this target never overrides that, since --force or --reset-hooks-path would change your git
# setup. DEVELOPMENT.md says what to do then.
.PHONY: hooks
hooks: ## install the git hooks of lefthook.yml (pre-commit: make check)
	@$(GO_TOOL) lefthook install

.PHONY: tools
tools: $(GOLANGCI_LINT) $(GORELEASER) $(SHELLCHECK) $(TYPOS) $(ZIZMOR) ## download the pinned tools into bin/ (and the Go tools of tools/go.mod)
	@go -C tools mod download

# Print a make variable, so CI reads the pins and tool paths from here: `make -s print-GORELEASER_VERSION`. A name make
# does not know fails, so a misspelled pin stops CI instead of handing it an empty string.
print-%:
	@if [ "$(origin $*)" = undefined ]; then \
		echo "❌ make variable $* is not defined" >&2; \
		exit 1; \
	fi
	@printf '%s\n' '$($*)'

#==========================================================================================
##@ Release
#==========================================================================================
# Releases are built in CI: pushing a v*.*.* tag runs .github/workflows/release.yml
# (goreleaser: zips, debs, the ghcr.io container image, the web UI zip).

.PHONY: check-branch
check-branch:
	@current_branch=$$(git symbolic-ref --short HEAD) && \
	if [ "$$current_branch" != "main" ]; then \
		echo "Error: You are on branch '$$current_branch'. Please switch to 'main'."; \
		exit 1; \
	fi

.PHONY: check-git-clean
check-git-clean: # check the git tree is clean: no staged, unstaged or untracked changes
	@dirty=$$(git status --porcelain) && \
	if [ -n "$$dirty" ]; then \
		echo "❌ git tree is not clean:"; \
		echo "$$dirty"; \
		exit 1; \
	fi

# Runs the checks one after the other, the cheap ones first, and stops at the first that fails: the version format,
# check-branch, check-git-clean, the whole verify, then vuln and ui-audit, before any tag is deleted or created, so a
# new CVE never leaves the old tag deleted. They are recipe lines, not prerequisites, which make -j could run in parallel. TAG_SHA
# is HEAD when make reads the Makefile, before verify starts, and the tag points at it, so a commit made during a long
# verify is never tagged unverified. A simply expanded target-specific variable, so make -n only prints the tag
# command, with the SHA in it. Make expands it on every run, of any target, so git's error outside a repository or
# before the first commit goes to /dev/null; the recipe fails on the empty TAG_SHA instead. Deleting the old tag,
# locally and on origin, may fail because there is none, so those failures are ignored; the final push may not fail
# silently: by then the remote tag may already be deleted, so a network, auth or protected-tag failure fails make tag.
tag: TAG_SHA := $(shell git rev-parse --verify HEAD 2>/dev/null)
tag: ## run verify, vuln and ui-audit on HEAD, then create and push the git tag that publishes a new release (main, clean tree)
	@[ "${version}" ] || ( echo ">> version is not set, usage: make tag version=\"v1.2.3\" "; exit 1 )
	@echo "$(version)" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$$' || ( echo ">> version \"$(version)\" must look like v1.2.3 (leading v): release.yml only publishes v*.*.* tags"; exit 1 )
	@[ -n "$(TAG_SHA)" ] || ( echo "❌ could not read the HEAD commit"; exit 1 )
	@$(MAKE) --no-print-directory check-branch
	@$(MAKE) --no-print-directory check-git-clean
	@$(MAKE) --no-print-directory verify
	@$(MAKE) --no-print-directory vuln
	@$(MAKE) --no-print-directory ui-audit
	@git tag -d $(version) || true
	@git tag -a $(version) $(TAG_SHA) -m "Release version: $(version)"
	@git push --delete origin $(version) || true
	@git push origin $(version)

clean: ## remove build output and the local database and job logs of `make run` (demo data included)
	@rm -rf dist $(RUN_DATA_DIR) zarf/appData/job-logs


#==========================================================================================
#  Help
#==========================================================================================
.PHONY: help
help: # Display this help.
	@awk 'BEGIN {FS = ":.*##"; printf "\nUsage:\n  make \033[36m<target>\033[0m\n"} /^[a-zA-Z_0-9-]+:.*?##/ { printf "  \033[36m%-15s\033[0m %s\n", $$1, $$2 } /^##@/ { printf "\n\033[1m%s\033[0m\n", substr($$0, 5) } ' $(MAKEFILE_LIST)
