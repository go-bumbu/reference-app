COMMIT_SHA_SHORT ?= $(shell git rev-parse --short=12 HEAD)
PWD_DIR := ${CURDIR}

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

lint: ## run go linter
	# depends on https://github.com/golangci/golangci-lint
	@golangci-lint run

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
	@npx -y @stoplight/spectral-cli@6.15.0 lint docs/openapi/api-v0.yaml --ruleset .spectral.yaml --fail-severity=warn

# Go tools pinned in tools/go.mod, a separate module so the main go.mod gets no tool dependencies. -modfile reads the
# tool versions from tools/go.mod but keeps the repo root as the working directory, so relative paths still work.
# Change the tools with `go -C tools get -tool <module>@<version>` and `go -C tools mod tidy`, never with -modfile from
# the root: with -modfile the module root stays the repo root, so tidy and get would act on the main module's packages.
GO_TOOL := go tool -modfile=tools/go.mod

# go-licence-detector (https://github.com/elastic/go-licence-detector) is pinned in tools/go.mod.
license-check: ## check for invalid licenses
	@go list -m -mod=readonly  -json all  | $(GO_TOOL) go-licence-detector -includeIndirect -rules zarf/allowedLicenses.json

# go mod verify skips modules that are not in the module cache, so download them first (a cold CI cache would check nothing).
.PHONY: mod-verify
mod-verify: ## check the downloaded modules match go.sum
	@go mod download
	@go mod verify

# Highest go line go.mod may have. `go get` raises it silently when a dependency needs a newer Go, and every consumer of
# the module inherits it as their minimum; raise GO_FLOOR on purpose, not by accident.
GO_FLOOR ?= 1.26.0
.PHONY: go-floor-check
go-floor-check: ## check the go line of go.mod is not above GO_FLOOR
	@go_line=$$(go list -m -f '{{.GoVersion}}') && \
	highest=$$(printf '%s\n%s\n' "$(GO_FLOOR)" "$$go_line" | sort -V | tail -n 1) && \
	if [ "$$go_line" != "$(GO_FLOOR)" ] && [ "$$highest" = "$$go_line" ]; then \
		echo "❌ go.mod go line $$go_line is above GO_FLOOR $(GO_FLOOR): lower it, or raise GO_FLOOR on purpose"; \
		exit 1; \
	fi && \
	echo "✅ go.mod go line $$go_line is not above GO_FLOOR $(GO_FLOOR)"

COVERAGE_THRESHOLD ?= 70
# Reads the profile of `make test` (no test run of its own): each package under internal/ and libs/ must reach the
# threshold. A profile block is "dir/file.go:pos numStmts count", so a package is the dir of its blocks.
.PHONY: coverage
coverage: ## gate per-package coverage of internal/ and libs/ on the cover profile of `make test`
	@if [ ! -f $(COVER_PROFILE) ]; then \
		echo "❌ $(COVER_PROFILE) not found: run make test first"; \
		exit 1; \
	fi
	@go list ./internal/... ./libs/... | awk -v threshold=$(COVERAGE_THRESHOLD) ' \
		FNR == 1 && NR == 1 { next } \
		NR == FNR { \
			pkg = $$1; sub(/\/[^\/]*:.*$$/, "", pkg); \
			if (!($$1 in stmts)) { stmts[$$1] = $$2; total[pkg] += $$2 } \
			if ($$3 > 0 && !($$1 in hit)) { hit[$$1] = 1; covered[pkg] += $$2 } \
			next \
		} \
		{ \
			if (!total[$$1]) { print "⚠️ No coverage data for " $$1; fail = 1; next } \
			pct = 100 * covered[$$1] / total[$$1]; \
			if (pct < threshold) { printf "❌ Coverage in %s is %.1f%%, below %s%%!\n", $$1, pct, threshold; fail = 1 } \
			else printf "✅ %s %.1f%%\n", $$1, pct \
		} \
		END { exit fail }' $(COVER_PROFILE) -

ui-test: ## run the web UI type check and unit tests (needs node)
	@cd webui && npm test

.PHONY: verify
verify: ## run all checks; runs every check and fails if any fail
	@fail=0; \
	for target in mod-verify go-floor-check test license-check lint coverage spec-lint ui-test; do \
		echo "==================== make $$target ===================="; \
		$(MAKE) --no-print-directory $$target || fail=1; \
	done; \
	if [ $$fail -ne 0 ]; then \
		echo "❌ verify failed (see above)"; \
		exit 1; \
	fi; \
	echo "✅ verify passed"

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

build: package-ui ## use goreleaser to build to current OS/Arch, web UI included
	@goreleaser build --auto-snapshot --clean --single-target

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

tag: check-git-clean check-branch ## create a git tag to publish a new release
	@[ "${version}" ] || ( echo ">> version is not set, usage: make tag version=\"v1.2.3\" "; exit 1 )
	@echo "$(version)" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$$' || ( echo ">> version \"$(version)\" must look like v1.2.3 (leading v): release.yml only publishes v*.*.* tags"; exit 1 )
	@git tag -d $(version) || true
	@git tag -a $(version) -m "Release version: $(version)"
	@git push --delete origin $(version) || true
	@git push origin $(version) || true

clean: ## remove build output and the local database and job logs of `make run` (demo data included)
	@rm -rf dist $(RUN_DATA_DIR) zarf/appData/job-logs


#==========================================================================================
#  Help
#==========================================================================================
.PHONY: help
help: # Display this help.
	@awk 'BEGIN {FS = ":.*##"; printf "\nUsage:\n  make \033[36m<target>\033[0m\n"} /^[a-zA-Z_0-9-]+:.*?##/ { printf "  \033[36m%-15s\033[0m %s\n", $$1, $$2 } /^##@/ { printf "\n\033[1m%s\033[0m\n", substr($$0, 5) } ' $(MAKEFILE_LIST)
