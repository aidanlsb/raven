.PHONY: all build test test-integration test-all vuln lint fmt check clean install hooks-install hooks-uninstall release-preflight release-next release-auto release-changelog release-tag release eval eval-check eval-regrade

COVERAGE_DIR := .tmp/coverage
COVERAGE_PROFILE := $(COVERAGE_DIR)/unit.out
COVERAGE_INTEGRATION_PROFILE := $(COVERAGE_DIR)/integration.out
COVERAGE_MERGED_PROFILE := $(COVERAGE_DIR)/coverage.out
COVERAGE_HTML := $(COVERAGE_DIR)/coverage.html
COVERAGE_MIN ?= 55.0

GOLANGCI_LINT_VERSION ?= v2.9.0
GOLANGCI_LINT_MODULE := github.com/golangci/golangci-lint/v2/cmd/golangci-lint
GOVULNCHECK_VERSION ?= v1.9.0
GOVULNCHECK_MODULE := golang.org/x/vuln/cmd/govulncheck
GO_MOD_VERSION := $(shell sed -n 's/^go //p' go.mod | head -n 1)
GOLANGCI_LINT_TOOLCHAIN ?= go$(GO_MOD_VERSION)

# Default target
all: check build

# Build the binary
build:
	go build -o rvn ./cmd/rvn

# Run unit tests (fast, no build required)
test:
	go test -race ./...

# Run integration tests (slower, builds CLI binary)
test-integration:
	go test -race -tags=integration -v ./internal/cli ./internal/mcp ./internal/lsp ./internal/localapi

# Run all tests (unit + integration)
test-all: test test-integration

# Validate the agent eval fixture, cases, and reference RQL. Does not call a model.
eval-check: build
	go run ./eval/cmd/eval --check

# Run the agent eval suite. Needs EVAL_AGENT_CMD; not part of CI or make test.
# Usage: make eval EVAL_ARGS='--modes files,keyword'
eval: build
	go run ./eval/cmd/eval $(EVAL_ARGS)

# Re-grade an existing report against the current cases. Does not call an agent.
eval-regrade:
	go run ./eval/cmd/eval --regrade $(EVAL_ARGS)

# Scan source and dependencies for reachable known vulnerabilities
vuln:
	go run $(GOVULNCHECK_MODULE)@$(GOVULNCHECK_VERSION) ./...

# Run tests with coverage
test-coverage:
	mkdir -p $(COVERAGE_DIR)
	go test -race -coverprofile=$(COVERAGE_PROFILE) ./...
	go test -race -coverpkg=./... -coverprofile=$(COVERAGE_INTEGRATION_PROFILE) -tags=integration -v ./internal/cli ./internal/mcp ./internal/lsp ./internal/localapi
	go run ./scripts/merge_coverprofiles.go $(COVERAGE_MERGED_PROFILE) $(COVERAGE_PROFILE) $(COVERAGE_INTEGRATION_PROFILE)
	go tool cover -html=$(COVERAGE_MERGED_PROFILE) -o $(COVERAGE_HTML)

coverage-check: test-coverage
	@summary="$$(go tool cover -func=$(COVERAGE_MERGED_PROFILE) | tail -n 1)"; \
	echo "$$summary"; \
	actual="$$(echo "$$summary" | awk '{gsub(/%/, "", $$NF); print $$NF}')"; \
	awk -v actual="$$actual" -v min="$(COVERAGE_MIN)" 'BEGIN { if (actual + 0 < min + 0) exit 1 }' || \
		(echo "Coverage $$actual% is below required minimum $(COVERAGE_MIN)%." && exit 1)

# Run linter with golangci-lint v2.
# Explicitly requires a local v2 binary.
# Force project go.mod toolchain for lint to avoid package-loading regressions.
lint:
	@version="$$(golangci-lint --version 2>/dev/null || true)"; \
	case "$$version" in \
		*"version v2."*|*"version 2."*) GOTOOLCHAIN=$(GOLANGCI_LINT_TOOLCHAIN) golangci-lint run ;; \
		"") \
			echo "golangci-lint v2 not found in PATH. Install with: make tools"; \
			exit 1; \
			;; \
		*) \
			echo "golangci-lint v2 is required, found: $$version"; \
			echo "Install pinned version with: go install $(GOLANGCI_LINT_MODULE)@$(GOLANGCI_LINT_VERSION)"; \
			exit 1; \
			;; \
	esac

# Install repository-local Git hooks
hooks-install:
	@git config core.hooksPath .githooks
	@chmod +x .githooks/pre-commit
	@echo "Installed hooks from .githooks/"

# Remove repository-local Git hooks path
hooks-uninstall:
	@current="$$(git config --get core.hooksPath || true)"; \
	if [ "$$current" = ".githooks" ]; then \
		git config --unset core.hooksPath; \
		echo "Removed .githooks hooks path"; \
	else \
		echo "core.hooksPath is '$$current' (nothing to unset)"; \
	fi

# Format code
fmt:
	gofmt -s -w .
	goimports -w -local github.com/aidanlsb/raven .

# Check formatting without modifying files
fmt-check:
	@test -z "$$(gofmt -l .)" || (echo "Run 'make fmt' to fix formatting" && gofmt -l . && exit 1)

# Run all checks (formatting, linting, tests)
check: fmt-check lint test

# Release gate used by CI release workflow and local release automation
release-preflight: check test-integration vuln

# Compute the next stable semver release tag from existing tags.
# Usage: make release-next BUMP=patch|minor|major
release-next:
	@test -n "$(BUMP)" || (echo "Usage: make release-next BUMP=patch|minor|major"; exit 1)
	@echo "$(BUMP)" | grep -Eq '^(patch|minor|major)$$' || (echo "BUMP must be one of: patch, minor, major"; exit 1)
	@latest="$$(git tag --list 'v[0-9]*.[0-9]*.[0-9]*' --sort=-v:refname | head -n 1)"; \
	if [ -z "$$latest" ]; then \
		latest="v0.0.0"; \
	fi; \
	major="$$(echo "$${latest#v}" | cut -d. -f1)"; \
	minor="$$(echo "$${latest#v}" | cut -d. -f2)"; \
	patch="$$(echo "$${latest#v}" | cut -d. -f3)"; \
	case "$(BUMP)" in \
		major) major=$$((major + 1)); minor=0; patch=0 ;; \
		minor) minor=$$((minor + 1)); patch=0 ;; \
		patch) patch=$$((patch + 1)) ;; \
	esac; \
	echo "v$$major.$$minor.$$patch"

# Compute next version from BUMP and run full guarded release flow.
# Usage: make release-auto BUMP=patch|minor|major
release-auto:
	@next="$$( $(MAKE) --no-print-directory release-next BUMP=$(BUMP) )"; \
	echo "Computed release tag: $$next"; \
	$(MAKE) release VERSION="$$next"

# Validate changelog contains an entry for the release version.
# Usage: make release-changelog VERSION=v0.2.0
release-changelog:
	@test -n "$(VERSION)" || (echo "Usage: make release-changelog VERSION=vX.Y.Z"; exit 1)
	@test -f CHANGELOG.md || (echo "CHANGELOG.md not found"; exit 1)
	@grep -Eq '^## \[$(VERSION)\]' CHANGELOG.md || (echo "CHANGELOG.md is missing a section for $(VERSION). Add '## [$(VERSION)] - YYYY-MM-DD' before releasing."; exit 1)

# Clean build artifacts
clean:
	rm -f rvn
	rm -rf $(COVERAGE_DIR)

# Install the binary to $GOPATH/bin
install:
	go install ./cmd/rvn

# Install development tools
tools:
	go install $(GOLANGCI_LINT_MODULE)@$(GOLANGCI_LINT_VERSION)
	go install golang.org/x/tools/cmd/goimports@latest

# Tidy go.mod
tidy:
	go mod tidy

# Quick check - just fmt and vet (faster than full lint)
quick:
	go fmt ./...
	go vet ./...

# Create an annotated release tag after validating repo state and running checks.
# Usage: make release-tag VERSION=v0.2.0
release-tag:
	@test -n "$(VERSION)" || (echo "Usage: make release-tag VERSION=vX.Y.Z"; exit 1)
	@echo "$(VERSION)" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$$' || (echo "VERSION must be semver, e.g. v1.2.3 or v1.2.3-rc.1"; exit 1)
	@test "$$(git rev-parse --abbrev-ref HEAD)" = "main" || (echo "Releases must be cut from main"; exit 1)
	@git diff --quiet || (echo "Working tree has unstaged changes"; exit 1)
	@git diff --cached --quiet || (echo "Index has staged but uncommitted changes"; exit 1)
	@if git rev-parse -q --verify "refs/tags/$(VERSION)" >/dev/null; then \
		echo "Tag already exists locally: $(VERSION)"; \
		exit 1; \
	fi
	@git fetch --tags --quiet
	@if git ls-remote --tags --exit-code origin "refs/tags/$(VERSION)" >/dev/null 2>&1; then \
		echo "Tag already exists on origin: $(VERSION)"; \
		exit 1; \
	fi
	@$(MAKE) --no-print-directory release-changelog VERSION="$(VERSION)"
	@echo "Running release preflight..."
	@$(MAKE) release-preflight
	@git tag -a "$(VERSION)" -m "Release $(VERSION)"
	@echo "Created tag $(VERSION)"

# Publish a release by creating and pushing a validated tag.
# Usage: make release VERSION=v0.2.0
release: release-tag
	@git push origin "$(VERSION)"
	@echo "Pushed $(VERSION). GitHub Actions release workflow will publish artifacts."
