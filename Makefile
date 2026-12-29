# Forge harness CLI — every command you need, in one place.
# Run `make help` to see them.

BINARY_NAME   := forge
BUILD_FOLDER  := bin
VERSION       ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT        ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
BUILD_DATE    ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
LDFLAGS       := -X harness_cli/internal/version.Version=$(VERSION) \
                 -X harness_cli/internal/version.Commit=$(COMMIT) \
                 -X harness_cli/internal/version.BuildDate=$(BUILD_DATE)
MIN_COVERAGE  := 60
# The e2e package runs nearly 250 tests against the real binary and takes far longer than Go's default
# 10-minute test timeout; feature 012 added the six-framework product runs and remote-repository scenarios.
# Raise the budget only with a reason; never shorten or skip tests to fit it. See docs/testing.
E2E_TIMEOUT   := 90m
# The real pinned-n8n container tests take about 6.5 minutes when the image is on the machine, so Go's default
# 10-minute package limit is too tight for tests/internal/services/simulate. Same rule as above. See docs/testing.
UNIT_TIMEOUT  := 30m
# Runs `go test` and names every skipped test with its reason: go test alone prints "ok" for a skipped test.
# Usage: $(GO_TEST) <label> <go test arguments...>
GO_TEST       := ./scripts/run_go_tests.sh
# The linter is pinned so every machine and CI report the same findings. It installs into ./bin.
# Offline, `make lint` prints NOT RUN; in CI (CI is set) a linter that cannot install fails the build.
GOLANGCI_LINT_VERSION := v2.16.0
GOLANGCI_LINT         := $(BUILD_FOLDER)/golangci-lint

.PHONY: help build setup run test test-e2e test-race test-sidecars test-runtime cover fmt fmt-check vet lint verify clean hooks

help: ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  %-12s %s\n", $$1, $$2}'

build: ## Build the forge binary into ./bin
	go build -ldflags "$(LDFLAGS)" -o $(BUILD_FOLDER)/$(BINARY_NAME) ./cmd/forge

setup: ## Install Forge's AI helper packages (npm ci in sidecars/typescript)
	cd sidecars/typescript && npm ci

run: ## Run forge without building, e.g. make run ARGS="status"
	go run ./cmd/forge $(ARGS)

test: ## Run unit and command tests
	$(GO_TEST) go-tests -timeout $(UNIT_TIMEOUT) ./...

test-e2e: ## Run end-to-end tests against the real binary
	$(GO_TEST) go-e2e -tags e2e -timeout $(E2E_TIMEOUT) ./tests/e2e/...

test-race: ## Run Go tests with the race detector (ADR 0005)
	$(GO_TEST) go-race -race -timeout $(UNIT_TIMEOUT) ./tests/internal/... ./internal/...

test-sidecars: ## Run the TypeScript and Python sidecar suites (NOT RUN when the toolchain is missing)
	./scripts/run_or_not_run.sh typescript-sidecar sidecars/typescript node 22.18 node --test
	./scripts/run_or_not_run.sh python-sidecar sidecars/python python3 3.11 python3 -m pytest -q

test-runtime: ## Run the TypeScript and Python runtime tests under internal/assets (NOT RUN when node or python is missing)
	./scripts/run_or_not_run.sh typescript-runtime internal/assets/typescript node 22.18 node --test "**/*.test.ts"
	PYTHONDONTWRITEBYTECODE=1 ./scripts/run_or_not_run.sh python-runtime internal/assets/python python3 3.11 python3 -m pytest -q -p no:cacheprovider tests

cover: ## Run tests with coverage and fail below MIN_COVERAGE percent
	$(GO_TEST) go-cover -timeout $(UNIT_TIMEOUT) -coverprofile=coverage.out -coverpkg=./internal/... ./tests/internal/...
	./scripts/check_coverage.sh coverage.out $(MIN_COVERAGE)

fmt: ## Format all Go code
	gofmt -w .

fmt-check: ## Fail if any Go file is not formatted
	@unformatted="$$(gofmt -l .)"; if [ -n "$$unformatted" ]; then echo "Not formatted:"; echo "$$unformatted"; exit 1; fi

vet: ## Run go vet (including e2e files)
	go vet ./...
	go vet -tags e2e ./...

lint: ## Run the strict golangci-lint config (.golangci.yml); installs the pinned linter into ./bin
	@if [ ! -x "$(GOLANGCI_LINT)" ] || ! "$(GOLANGCI_LINT)" version 2>/dev/null | grep -q "$(GOLANGCI_LINT_VERSION:v%=%)"; then \
		echo "lint: installing golangci-lint $(GOLANGCI_LINT_VERSION) into $(BUILD_FOLDER)/"; \
		GOBIN="$(CURDIR)/$(BUILD_FOLDER)" go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION) \
			|| { echo "lint: NOT RUN (could not install golangci-lint $(GOLANGCI_LINT_VERSION))"; [ -z "$$CI" ] || exit 1; exit 0; }; \
	fi; \
	"$(GOLANGCI_LINT)" run ./...

verify: fmt-check vet build test test-race test-e2e test-sidecars test-runtime cover lint ## Run every check (use before every PR)
	@echo "verify: all checks above ran"

clean: ## Remove build output
	rm -rf $(BUILD_FOLDER) coverage.out

hooks: ## Use the repo's git hooks (pre-commit)
	git config core.hooksPath .githooks
