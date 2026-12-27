GO ?= go

.PHONY: help build test test-e2e lint release

.DEFAULT_GOAL := help

help: ## Show this help
	@grep -hE '^[a-zA-Z0-9_-]+:.*?## .*$$' $(MAKEFILE_LIST) | sort | awk 'BEGIN {FS = ":.*?## "}; {printf "\033[36m%-12s\033[0m %s\n", $$1, $$2}'

build: ## Build every plugin into dist/
	$(GO) run ./cmd/build

test: ## Unit tests
	$(GO) test -race ./cmd/... ./name_case ./request_policy

test-e2e: build ## Run the built plugins in the released pdbq and pdbr images (needs Docker)
	$(GO) test -count=1 ./test

lint: ## Run golangci-lint (falls back to go vet)
	golangci-lint run ./... || $(GO) vet ./...

release: ## Cut a new release (prompts for version, tags, pushes)
	@set -e; \
	git diff --quiet && git diff --cached --quiet || { echo "error: working tree dirty — commit or stash first"; exit 1; }; \
	printf "New version (vX.Y.Z), the one in every plugin.yaml: "; read -r version; \
	echo "$$version" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+$$' || { echo "error: invalid version '$$version' (expected vX.Y.Z)"; exit 1; }; \
	if git rev-parse -q --verify "refs/tags/$$version" >/dev/null; then echo "error: tag $$version already exists"; exit 1; fi; \
	$(MAKE) test test-e2e; \
	$(GO) run ./cmd/build -version "$$version"; \
	git tag -a "$$version" -m "$$version"; \
	git push origin HEAD "$$version"
