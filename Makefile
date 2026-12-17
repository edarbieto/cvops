.DEFAULT_GOAL := help

API_DIR    := apps/api
ENGINE_DIR := apps/engine
WEB_DIR    := apps/web
DEV        := docker compose -f deploy/compose.dev.yaml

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
	cd $(API_DIR) && go vet ./... && test -z "$$(gofmt -l .)" && go mod tidy -diff

lint-engine:
	cd $(ENGINE_DIR) && uv run ruff check . && uv run ruff format --check .

lint-web:
	cd $(WEB_DIR) && pnpm lint && pnpm typecheck

# License checks of what each app ships: the Go modules in the API binary and the
# engine's runtime Python packages (the web app's runs in its build, scripts/licenses.ts).
.PHONY: licenses licenses-api licenses-engine
licenses: licenses-api licenses-engine ## Check third-party licenses

licenses-api:
	cd $(API_DIR) && go run ./cmd/licenses

licenses-engine:
	cd $(ENGINE_DIR) && uv run python scripts/licenses.py

.PHONY: test test-api test-engine test-web
test: test-api test-engine test-web ## Test all apps

# Integration tests use the dev database (`make dev`); they are skipped if it is down.
TEST_DATABASE_URL ?= postgres://cvops:cvops@localhost:55432/cvops?sslmode=disable
test-api:
	cd $(API_DIR) && TEST_DATABASE_URL="$(TEST_DATABASE_URL)" go test ./...

test-engine:
	cd $(ENGINE_DIR) && TEST_DATABASE_URL="$(TEST_DATABASE_URL)" uv run pytest

test-web:
	cd $(WEB_DIR) && pnpm typecheck && pnpm test

.PHONY: build build-api build-web
build: build-web build-api ## Build web assets and the API binary

build-web:
	cd $(WEB_DIR) && pnpm build

build-api:
	cd $(API_DIR) && go build -o bin/cvops-api ./cmd/cvops-api

.PHONY: images
images: ## Build the release images locally (cvops-api:local, cvops-engine:local)
	docker build -f $(API_DIR)/Dockerfile -t cvops-api:local .
	docker build -f $(ENGINE_DIR)/Dockerfile --target prod -t cvops-engine:local $(ENGINE_DIR)

.PHONY: sqlc
sqlc: ## Regenerate Go database code from SQL queries
	docker run --rm --user "$(shell id -u):$(shell id -g)" --volume "$(CURDIR)/$(API_DIR):/src" --workdir /src sqlc/sqlc:1.29.0 generate

.PHONY: dev dev-down dev-reset dev-logs
dev: ## Start the development stack with hot reload (web :5173, api :18080)
	$(DEV) up --build

dev-down: ## Stop the development stack
	$(DEV) down

dev-reset: ## Stop the development stack and delete its data volumes
	$(DEV) down -v

dev-logs: ## Follow logs of the development stack
	$(DEV) logs -f
