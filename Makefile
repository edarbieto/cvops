.DEFAULT_GOAL := help

API_DIR    := apps/api
ENGINE_DIR := apps/engine
WEB_DIR    := apps/web

.PHONY: help
help: ## List available targets
	@grep -E '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  %-16s %s\n", $$1, $$2}'

.PHONY: install
install: ## Install dependencies for all apps
	cd $(ENGINE_DIR) && uv sync
	cd $(WEB_DIR) && pnpm install --frozen-lockfile

.PHONY: lint lint-api lint-engine lint-web
lint: lint-api lint-engine lint-web ## Lint all apps

lint-api:
	cd $(API_DIR) && go vet ./... && test -z "$$(gofmt -l .)"

lint-engine:
	cd $(ENGINE_DIR) && uv run ruff check . && uv run ruff format --check .

lint-web:
	cd $(WEB_DIR) && pnpm lint && pnpm typecheck

.PHONY: test test-api test-engine test-web
test: test-api test-engine test-web ## Test all apps

test-api:
	cd $(API_DIR) && go test ./...

test-engine:
	cd $(ENGINE_DIR) && uv run pytest

test-web:
	cd $(WEB_DIR) && pnpm typecheck

.PHONY: build build-api build-web
build: build-web build-api ## Build web assets and the API binary

build-web:
	cd $(WEB_DIR) && pnpm build

build-api:
	cd $(API_DIR) && go build -o bin/cvops-api ./cmd/cvops-api
