default: help

prepare: ## install the dependencies
	@npm install

fmt: ## format the code
	@npm run format

fmt-check: ## check the code is formatted with prettier (make fmt fixes it)
	@npm run -s format:check

lint: ## run ESLint (eslint.config.js); a warning fails it too
	@npm run -s lint

type-check: ## check the types with vue-tsc
	@npm run -s type-check

run: ## run the dev server with hot reload; it proxies /api to the backend of `make run`
	@npm run dev

build: ## build a production release into dist/
	@npm run build

test: ## run the unit tests
	@npm test

coverage: ## run the unit tests and gate on the coverage thresholds of vitest.config.ts (report in coverage/)
	@npm run -s test:coverage

test-watch: ## run the unit tests in watch mode
	@npm run test:watch

.PHONY: default prepare fmt fmt-check lint type-check run build test coverage test-watch help
help: # Display this help.
	@awk 'BEGIN {FS = ":.*##"; printf "\nUsage:\n  make \033[36m<target>\033[0m\n"} /^[a-zA-Z_0-9-]+:.*?##/ { printf "  \033[36m%-15s\033[0m %s\n", $$1, $$2 } /^##@/ { printf "\n\033[1m%s\033[0m\n", substr($$0, 5) } ' $(MAKEFILE_LIST)
