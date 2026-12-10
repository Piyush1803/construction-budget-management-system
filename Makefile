# CBMS developer tasks. Needs Go (see go.mod), Docker, GNU make and a POSIX shell
# (Git Bash on Windows). Run `make help` for the list.

-include .env
export

TAILWIND_VERSION := v4.3.5
SQLC_VERSION     := 1.31.1

# Pick the Tailwind and sqlc standalone binaries for this machine.
UNAME_S := $(shell uname -s)
UNAME_M := $(shell uname -m)
ARCH_GO := $(if $(filter aarch64 arm64,$(UNAME_M)),arm64,amd64)
ARCH_TW := $(if $(filter aarch64 arm64,$(UNAME_M)),arm64,x64)
ifneq (,$(findstring MINGW,$(UNAME_S))$(findstring MSYS,$(UNAME_S)))
  OS_GO    := windows
  TW_ASSET := tailwindcss-windows-x64.exe
  EXE      := .exe
else ifeq ($(UNAME_S),Darwin)
  OS_GO    := darwin
  TW_ASSET := tailwindcss-macos-$(ARCH_TW)
else
  OS_GO    := linux
  TW_ASSET := tailwindcss-linux-$(ARCH_TW)
endif
TAILWIND := bin/tailwindcss$(EXE)
SQLC     := bin/sqlc$(EXE)

.PHONY: help
help: ## List the targets
	@grep -E '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN{FS=":.*?## "}{printf "  %-16s %s\n",$$1,$$2}'

$(TAILWIND):
	@mkdir -p bin
	curl -fsSL -o $@ https://github.com/tailwindlabs/tailwindcss/releases/download/$(TAILWIND_VERSION)/$(TW_ASSET)
	chmod +x $@

$(SQLC):
	@mkdir -p bin
	curl -fsSL https://github.com/sqlc-dev/sqlc/releases/download/v$(SQLC_VERSION)/sqlc_$(SQLC_VERSION)_$(OS_GO)_$(ARCH_GO).tar.gz | tar -xz -C bin sqlc$(EXE)

.PHONY: tools
tools: $(TAILWIND) $(SQLC) ## Download Tailwind and sqlc into bin/ (templ and staticcheck come from `go tool`)
	go mod download

.PHONY: templ
templ: ## Generate Go code from .templ files
	go tool templ generate

.PHONY: sqlc
sqlc: $(SQLC) ## Generate Go code from SQL queries
	$(SQLC) vet
	$(SQLC) generate

.PHONY: css
css: $(TAILWIND) ## Build the Tailwind stylesheet
	$(TAILWIND) -i internal/web/styles/input.css -o internal/web/static/css/app.css --minify

.PHONY: generate
generate: templ sqlc css ## Run every code generator

.PHONY: db-up
db-up: ## Start Postgres and Gotenberg
	docker compose up -d --wait db gotenberg

.PHONY: db-down
db-down: ## Stop the containers (data is kept)
	docker compose down

.PHONY: dev
dev: db-up templ css ## Run the app locally against the compose database
	go run ./cmd/app

.PHONY: seed
seed: ## Load the demo logins and projects (password = SEED_PASSWORD)
	go run ./cmd/seed

.PHONY: test
test: db-up css ## Run all tests (unit + database; css because the PDF handler embeds app.css); -race where cgo is available (not on plain Windows)
	go test $(if $(filter windows,$(OS_GO)),,-race) -count=1 ./...

.PHONY: vet
vet: ## go vet + staticcheck
	go vet ./...
	go tool staticcheck ./...

.PHONY: build
build: templ css ## Build the binary into bin/
	CGO_ENABLED=0 go build -trimpath -o bin/cbms ./cmd/app

.PHONY: docker
docker: ## Build the production image
	docker build -t cbms:dev .
