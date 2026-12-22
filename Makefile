GOLANGCI_LINT_VERSION := v2.16.0
SQLC_VERSION := v1.31.1

.PHONY: help tools gen gen-check db fmt fmt-check lint vet test test-race cover build web web-check check bot try lta-data

help: ## List targets
	@grep -E '^[a-z-]+:.*## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*## "} {printf "  %-10s %s\n", $$1, $$2}'

tools: ## Install the pinned golangci-lint and sqlc
	go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)
	go install github.com/sqlc-dev/sqlc/cmd/sqlc@$(SQLC_VERSION)

gen: ## Generate internal/store/storedb from the SQL queries and migrations
	sqlc generate

gen-check: ## Fail if the generated store code is out of date
	sqlc diff

db: ## Start Postgres in Docker Compose (needs DB_PASSWORD in .env)
	docker compose up -d --wait db

fmt: ## Format code (gofumpt, goimports)
	golangci-lint fmt ./...

fmt-check: ## Fail if code is not formatted
	golangci-lint fmt --diff ./...

lint: ## Run linters
	golangci-lint run ./...

vet: ## Run go vet
	go vet ./...

test: ## Run tests
	go test ./...

test-race: ## Run tests with the race detector
	go test -race -count=1 ./...

cover: ## Run tests with coverage
	go test -count=1 -cover ./...

build: ## Build all packages
	go build ./...

web: ## Build the route map app (frontend/) into internal/web/dist; needs Node
	cd frontend && npm ci && npm run build

web-check: ## Test the route map app and fail if its committed build is out of date
	cd frontend && npm ci && npm test && npm run build
	@test -z "$$(git status --porcelain -- internal/web/dist)" || \
		{ echo "internal/web/dist is out of date: run make web and commit it"; git status --short -- internal/web/dist; exit 1; }

check: gen-check fmt-check lint test-race web-check ## Everything CI would run (store tests need Docker)

bot: ## Run the Telegram bot (needs DATABASE_URL, TELEGRAM_BOT_TOKEN, GOOGLE_MAPS_API_KEY, LTA_ACCOUNT_KEY, ONEMAP_EMAIL, ONEMAP_PASSWORD; see make db)
	go run ./cmd/leaveby

# Example: make try FROM="Bartley MRT" TO="Oasis LRT" ARRIVE=13:00 ARGS=-tomorrow
try: ## Run the planner against live Google routing (OneMap for place search)
	go run ./cmd/try -from "$(FROM)" -to "$(TO)" -arrive "$(ARRIVE)" $(ARGS)

lta-data: ## Refresh bus stops, routes and services, station codes, fares and holidays (needs LTA_ACCOUNT_KEY)
	go run ./cmd/ltasnapshot
	git diff --stat -- internal/transitdata/data internal/fares/data
