GOLANGCI_LINT_VERSION := v2.16.0

.PHONY: help tools fmt fmt-check lint vet test test-race cover build check bot try lta-data

help: ## List targets
	@grep -E '^[a-z-]+:.*## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*## "} {printf "  %-10s %s\n", $$1, $$2}'

tools: ## Install the pinned golangci-lint
	go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)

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

check: fmt-check lint test-race ## Everything CI would run

bot: ## Run the Telegram bot, users kept in memory (needs TELEGRAM_BOT_TOKEN, GOOGLE_MAPS_API_KEY, ONEMAP_EMAIL, ONEMAP_PASSWORD)
	go run ./cmd/leaveby

# Example: make try FROM="Bartley MRT" TO="Oasis LRT" ARRIVE=13:00 ARGS=-tomorrow
try: ## Run the planner against live Google routing (OneMap for place search)
	go run ./cmd/try -from "$(FROM)" -to "$(TO)" -arrive "$(ARRIVE)" $(ARGS)

lta-data: ## Refresh bus stops, routes and services, station codes, fares and holidays (needs LTA_ACCOUNT_KEY)
	go run ./cmd/ltasnapshot
	git diff --stat -- internal/transitdata/data internal/fares/data
