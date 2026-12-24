# Booking app: common commands. Run `make help` for the list.

# Load local settings (copy .env.example to .env first).
-include .env
export

TAILWIND_VERSION := v4.3.5
HTMX_VERSION     := 2.0.11
GSAP_VERSION     := 3.15.1
LENIS_VERSION    := 1.3.32
INTER_VERSION    := 5.3.2
VENDOR_JS        := web/static/js/vendor/gsap.min.js web/static/js/vendor/ScrollTrigger.min.js web/static/js/vendor/lenis.min.js
FONTS            := web/static/fonts/inter-latin-wght-normal.woff2
TAILWIND         := bin/tailwindcss
# templ, sqlc, goose and staticcheck are pinned in tools/go.mod and built into bin/.
TEMPL            := bin/templ
SQLC             := bin/sqlc
GOOSE            := bin/goose
STATICCHECK      := bin/staticcheck

.DEFAULT_GOAL := help

.PHONY: help
help: ## Show this help
	@grep -h -E '^[a-zA-Z_-]+:.*## ' $(MAKEFILE_LIST) | awk 'BEGIN{FS=":.*## "}{printf "  \033[36m%-16s\033[0m %s\n", $$1, $$2}'

# ---------- setup ----------

.PHONY: setup
setup: .env tools web/static/js/htmx.min.js $(VENDOR_JS) $(FONTS) db-up generate migrate ## First-time setup: env file, tools, database, generated code
	@echo "Setup done. Run: make dev"

.env:
	cp .env.example .env

.PHONY: tools
tools: $(TEMPL) $(SQLC) $(GOOSE) $(STATICCHECK) $(TAILWIND) ## Build the pinned dev tools into bin/

$(TEMPL): tools/go.mod
	go -C tools build -o ../$@ github.com/a-h/templ/cmd/templ
$(SQLC): tools/go.mod
	go -C tools build -o ../$@ github.com/sqlc-dev/sqlc/cmd/sqlc
$(GOOSE): tools/go.mod
	go -C tools build -o ../$@ github.com/pressly/goose/v3/cmd/goose
$(STATICCHECK): tools/go.mod
	go -C tools build -o ../$@ honnef.co/go/tools/cmd/staticcheck

$(TAILWIND):
	@mkdir -p bin
	curl -sSL -o $(TAILWIND) https://github.com/tailwindlabs/tailwindcss/releases/download/$(TAILWIND_VERSION)/tailwindcss-linux-x64
	chmod +x $(TAILWIND)

web/static/js/htmx.min.js:
	curl -sSL -o $@ https://unpkg.com/htmx.org@$(HTMX_VERSION)/dist/htmx.min.js

# Homepage motion libraries and font (committed; served by our own origin
# because the CSP only allows 'self').
web/static/js/vendor/gsap.min.js web/static/js/vendor/ScrollTrigger.min.js:
	@mkdir -p $(@D)
	curl -sSLf -o $@ https://unpkg.com/gsap@$(GSAP_VERSION)/dist/$(@F)

web/static/js/vendor/lenis.min.js:
	@mkdir -p $(@D)
	curl -sSLf https://unpkg.com/lenis@$(LENIS_VERSION)/dist/lenis.min.js | sed 's#//\# sourceMappingURL=.*##' > $@

web/static/fonts/inter-latin-wght-normal.woff2:
	@mkdir -p $(@D)
	curl -sSLf -o $@ https://cdn.jsdelivr.net/npm/@fontsource-variable/inter@$(INTER_VERSION)/files/$(@F)

# ---------- run ----------

.PHONY: run
run: generate ## Build assets and run the server
	go run ./cmd/app serve

# Live reload builds its CSS here (git ignores tmp/) and -overlay swaps it in,
# so the committed app.css only changes on `make generate`.
DEV_CSS := tmp/app.css

.PHONY: dev
dev: $(TEMPL) $(TAILWIND) ## Run with live reload, open http://localhost:7331
	@mkdir -p tmp
	@echo '{"Replace": {"web/static/css/app.css": "$(DEV_CSS)"}}' > tmp/overlay.json
	@$(TAILWIND) -i web/styles/input.css -o $(DEV_CSS)
	@trap 'trap - EXIT INT TERM; kill 0' EXIT INT TERM; \
	$(TAILWIND) -i web/styles/input.css -o $(DEV_CSS) --watch=always & \
	$(TEMPL) generate --watch --proxy="http://localhost:8082" --proxybind="0.0.0.0" -open-browser=false \
		--cmd="go run -overlay tmp/overlay.json ./cmd/app serve" --watch-pattern='(.+\.go$$)|(.+\.templ$$)|(.+\.css$$)'

.PHONY: build
build: generate ## Build the binary into bin/app
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/app ./cmd/app

# ---------- code generation ----------

.PHONY: generate
generate: templ sqlc css ## Run all code generators

.PHONY: templ
templ: $(TEMPL) ## Generate Go code from .templ files
	$(TEMPL) generate

.PHONY: sqlc
sqlc: $(SQLC) ## Generate Go code from SQL queries
	$(SQLC) generate

.PHONY: css
css: $(TAILWIND) ## Build Tailwind CSS
	$(TAILWIND) -i web/styles/input.css -o web/static/css/app.css --minify

# ---------- quality ----------

.PHONY: test
test: ## Run tests (DB tests use TEST_DATABASE_URL; -p 2 stays under Postgres's 100 connections)
	go test -p 2 ./...

.PHONY: test-race
test-race: ## Run tests with the race detector
	go test -race -p 2 ./...

.PHONY: test-stress
test-stress: ## Engine + generator 50x with -race (run before closing a milestone)
	go test -race -count=50 -timeout=60m ./internal/booking/... ./internal/schedule/...

.PHONY: e2e
e2e: ## Golden paths in a phone-size browser (E2E_BASE_URL, default localhost:8082; never production)
	cd e2e && npm ci --no-audit --no-fund && npx playwright install chromium-headless-shell && npx playwright test

.PHONY: lint
lint: $(STATICCHECK) ## go vet + staticcheck
	go vet ./...
	$(STATICCHECK) ./...

.PHONY: fmt
fmt: $(TEMPL) ## Format Go and templ files
	gofmt -w cmd internal migrations web
	$(TEMPL) fmt web

.PHONY: check-generated
check-generated: generate ## Fail if generated code is out of date (used in CI)
	@git diff --exit-code -- internal/store web || (echo "Generated code is out of date: run 'make generate' and commit." && exit 1)

# ---------- database ----------

.PHONY: db-up
db-up: ## Start Postgres in Docker
	docker compose up -d --wait

.PHONY: db-down
db-down: ## Stop Docker services (data is kept)
	docker compose down

.PHONY: db-reset
db-reset: ## Delete ALL local data and start fresh
	docker compose down -v
	$(MAKE) db-up migrate

.PHONY: migrate
migrate: ## Apply all migrations
	go run ./cmd/app migrate up

.PHONY: migrate-down
migrate-down: ## Roll back the last migration (dev only)
	go run ./cmd/app migrate down

.PHONY: migrate-status
migrate-status: ## Show migration status
	go run ./cmd/app migrate status

.PHONY: migration
migration: $(GOOSE) ## Create a new migration: make migration name=add_providers
	@test -n "$(name)" || (echo "usage: make migration name=add_providers" && exit 1)
	$(GOOSE) -dir migrations -s create $(name) sql

.PHONY: seed
seed: ## Add demo providers (barbers, yoga, turf) and generate their slots
	go run ./cmd/app seed

.PHONY: psql
psql: ## Open a psql shell on the dev database
	psql "$(DATABASE_URL)"
