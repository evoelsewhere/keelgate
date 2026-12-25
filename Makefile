# keelgate Control Plane - Development Makefile
# ===========================================

# Load environment variables from .env if it exists
-include .env
export

# Go parameters
GOCMD=go
GOBUILD=$(GOCMD) build
GOCLEAN=$(GOCMD) clean
GOTEST=$(GOCMD) test
GOGET=$(GOCMD) get
GOMOD=$(GOCMD) mod
GOFMT=gofmt
GOLINT=golangci-lint

# Project directories
BACKEND_DIR=./backend
FRONTEND_DIR=./frontend

# Gitignored frontend files that tsc or ESLint read, the installed packages and the Node version, hashed for
# scripts/check-cache.sh: tsconfig includes next-env.d.ts and .next types, and ESLint lints the test report folders.
FRONTEND_IGNORED_INPUTS = $$(node --version) $$(cd $(FRONTEND_DIR) && find next-env.d.ts .next/types .next/dev/types \
  coverage test-results playwright-report node_modules/.pnpm/lock.yaml -type f 2>/dev/null | sort | tr '\n' '\0' \
  | xargs -0 shasum 2>/dev/null | shasum)

# Binary output
BINARY_DIR=.bin

# Tool versions live in versions.hcl, which docker buildx bake also reads. HCL
# quotes each value, so strip the quotes after the include.
include versions.hcl
$(foreach v,$(shell sed -n 's/^\([A-Z_]*\) *=.*/\1/p' versions.hcl),$(eval $(v) := $(patsubst "%",%,$($(v)))))

# Backing-service defaults. `.env` holds only machine-local secrets, so these
# mirror the defaults in docker-compose.yml and are overridable from .env.
DB_HOST ?= localhost
DB_PORT ?= 5432
DB_USER ?= keelgate
DB_NAME ?= keelgate
DB_PASSWORD ?= keelgate
REDIS_HOST ?= localhost
REDIS_PORT ?= 6379
REDIS_PASSWORD ?= keelgate

# The local development domain: the dashboard at <domain>, the API at api.<domain>, Dex at dex.<domain>:5556.
# Distinct domains let one browser reach several local stacks. override applies the default to an empty command-line value too.
override KEELGATE_LOCAL_DOMAIN := $(or $(KEELGATE_LOCAL_DOMAIN),local.keelgate.evoelsewhere.asia)
# The API's host: KEELGATE_API_HOST, as compose.yaml reads it, or api.<domain>.
LOCAL_API_HOST := $(or $(KEELGATE_API_HOST),api.$(KEELGATE_LOCAL_DOMAIN))

# Database connection string
DB_URL=postgres://$(DB_USER):$(DB_PASSWORD)@$(DB_HOST):$(DB_PORT)/$(DB_NAME)?sslmode=disable


# Frontend public URL — baked into the Next.js client bundle at Docker build time.
# Override for non-local environments (e.g. CI): NEXT_PUBLIC_APP_URL=https://my.host docker buildx bake -f docker-bake.hcl -f versions.hcl keelgate-frontend
NEXT_PUBLIC_APP_URL ?= https://local.keelgate.evoelsewhere.asia:8443

# Docker image publishing (generic backend/Dockerfile via docker buildx bake)
DOCKER_BAKE_FILE ?= docker-bake.hcl
IMAGE_REGISTRY ?= ghcr.io
IMAGE_NAMESPACE ?= evoelsewhere
IMAGE_TAG ?= latest
IMAGE_REPOSITORY_PREFIX ?= $(IMAGE_REGISTRY)/$(IMAGE_NAMESPACE)/keelgate-
BACKEND_IMAGE_GROUP ?= backend-images
DOCKER_BUILD_PLATFORMS ?= linux/amd64
DOCKER_PUSH_PLATFORMS ?= linux/amd64,linux/arm64

# Colors for output
COLOR_RESET=\033[0m
COLOR_BOLD=\033[1m
COLOR_RED=\033[31m
COLOR_GREEN=\033[32m
COLOR_YELLOW=\033[33m
COLOR_BLUE=\033[36m

.DEFAULT_GOAL := help

# ===========================================
# Help Target
# ===========================================

# The day-to-day targets come first. Everything else is listed below them, in
# file order. A new engineer should not have to read 100 targets to find `up`.
COMMON_TARGETS := setup up down reset auth redeploy test check

.PHONY: help
help: ## Display this help screen
	@echo "$(COLOR_BOLD)keelgate Control Plane$(COLOR_RESET)"
	@echo ""
	@echo "$(COLOR_BOLD)Start here$(COLOR_RESET)"
	@for t in $(COMMON_TARGETS); do \
		desc=$$(grep -Eh "^$$t:.*?## " $(MAKEFILE_LIST) | head -1 | sed 's/^[^#]*## //'); \
		printf "  $(COLOR_GREEN)%-20s$(COLOR_RESET) %s\n" "$$t" "$$desc"; \
	done
	@echo ""
	@echo "$(COLOR_BOLD)All targets$(COLOR_RESET)"
	@grep -Eh '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | \
		awk 'BEGIN {FS = ":.*?## "}; {printf "  $(COLOR_BLUE)%-20s$(COLOR_RESET) %s\n", $$1, $$2}'
	@echo ""

# ===========================================
# Setup & Installation
# ===========================================

# Generates .env rather than copying a template. Everything with a safe default
# lives in deploy/compose, so the file holds only machine-local secrets.
# Never overwrites: the Postgres volume bakes DB_PASSWORD at first init, and the
# Compose secrets are built from these values.
.PHONY: env
env: ## Generate .env with machine-local secrets (existing .env keeps its values; missing keys are appended)
	@if [ -f .env ]; then \
		echo "$(COLOR_YELLOW).env already exists, leaving its values alone$(COLOR_RESET)"; \
		if ! grep -q '^KEELGATE_TRIGGERS_ENCRYPTION_KEY=' .env; then \
			printf '\n%s\n%s\n%s\n' \
				"# At-rest key for webhook signing secrets. keelgate-triggers refuses to" \
				"# start without it; there is no in-code fallback." \
				"KEELGATE_TRIGGERS_ENCRYPTION_KEY=$$(openssl rand -base64 32)" >> .env; \
			echo "$(COLOR_GREEN)✓ appended a generated KEELGATE_TRIGGERS_ENCRYPTION_KEY$(COLOR_RESET)"; \
			echo "$(COLOR_YELLOW)  Webhook sources created before this used the old built-in dev key and can no longer be decrypted; rotate their secrets.$(COLOR_RESET)"; \
		fi; \
		if ! grep -q '^KEELGATE_SECRETS_ENCRYPTION_KEY=' .env; then \
			printf '\n%s\n%s\n%s\n' \
				"# At-rest key for the credentials added in the console. Losing it loses them." \
				"# Services refuse to start without it." \
				"KEELGATE_SECRETS_ENCRYPTION_KEY=$$(openssl rand -base64 32)" >> .env; \
			echo "$(COLOR_GREEN)✓ appended a generated KEELGATE_SECRETS_ENCRYPTION_KEY$(COLOR_RESET)"; \
		fi; \
	else \
		printf '%s\n' \
			"# Generated by 'make setup'. Machine-local and gitignored." \
			"# Everything with a safe default lives in docker-compose.yml." \
			"# See .env.example for the optional overrides." \
			"" \
			"# Local Postgres and Redis. Fixed, not secret: they listen on loopback," \
			"# and the Postgres volume bakes this password at first initialisation." \
			"DB_PASSWORD=keelgate" \
			"REDIS_PASSWORD=keelgate" \
			"" \
			"# Real secrets, generated per machine." \
			"BFF_SESSION_SECRET=$$(openssl rand -base64 32)" \
			"" \
			"# At-rest key for webhook signing secrets. keelgate-triggers refuses to" \
			"# start without it; there is no in-code fallback." \
			"KEELGATE_TRIGGERS_ENCRYPTION_KEY=$$(openssl rand -base64 32)" \
			"" \
			"# At-rest key for the credentials added in the console. Losing it loses them." \
			"KEELGATE_SECRETS_ENCRYPTION_KEY=$$(openssl rand -base64 32)" \
			> .env; \
		echo "$(COLOR_GREEN)✓ .env generated with machine-local secrets$(COLOR_RESET)"; \
	fi

.PHONY: setup
setup: env install-tools tidy frontend-install hooks setup-dns setup-tls ## Once per machine: generate .env, install tools, git hooks, local DNS and TLS
	@echo "$(COLOR_GREEN)✓ Setup complete$(COLOR_RESET)"
	@echo "$(COLOR_BLUE)Next: 'make up'$(COLOR_RESET)"

.PHONY: setup-dns
setup-dns: ## Verify *.local.keelgate.evoelsewhere.asia resolves (public wildcard record; no local DNS config needed)
	@chmod +x scripts/setup-dns.sh
	@bash scripts/setup-dns.sh

.PHONY: hooks
hooks: ## Configure git to use the project's tracked hooks from .githooks/, sign commits and add DCO sign-offs
	@git config core.hooksPath .githooks
	@echo "$(COLOR_GREEN)✓ Git hooks installed (.githooks/)$(COLOR_RESET)"
	@echo "Configuring DCO sign-off..."
	@if [ -n "$$(git config user.name)" ] && [ -n "$$(git config user.email)" ]; then \
		echo "$(COLOR_GREEN)✓ Commits are signed off as $$(git config user.name) <$$(git config user.email)>$(COLOR_RESET)"; \
	else \
		echo "$(COLOR_YELLOW)! Set git user.name and user.email so commits can be signed off, then run: make hooks$(COLOR_RESET)"; \
	fi
	@echo "Configuring commit signing..."
	@bash scripts/setup-signing.sh

# ===========================================
# Worktree Management
# ===========================================

.PHONY: worktree-new
worktree-new: ## Create a sibling worktree for a branch (usage: make worktree-new BRANCH=feature/my-feature)
	$(if $(BRANCH),,$(error BRANCH is required — usage: make worktree-new BRANCH=feature/my-feature))
	@SLUG=$$(echo "$(BRANCH)" | tr '/' '-'); \
	WORKTREE_DIR="../keelgate-$$SLUG"; \
	if [ -d "$$WORKTREE_DIR" ]; then \
		echo "$(COLOR_YELLOW)⚠ Worktree already exists at $$WORKTREE_DIR$(COLOR_RESET)"; \
		exit 1; \
	fi; \
	echo "$(COLOR_YELLOW)Creating worktree for branch '$(BRANCH)'...$(COLOR_RESET)"; \
	git fetch origin main --quiet; \
	if git show-ref --verify --quiet "refs/heads/$(BRANCH)"; then \
		git worktree add "$$WORKTREE_DIR" "$(BRANCH)"; \
	elif git show-ref --verify --quiet "refs/remotes/origin/$(BRANCH)"; then \
		git worktree add --track -b "$(BRANCH)" "$$WORKTREE_DIR" "origin/$(BRANCH)"; \
	else \
		git worktree add -b "$(BRANCH)" "$$WORKTREE_DIR" origin/main; \
		git push origin "$(BRANCH)"; \
		git -C "$$WORKTREE_DIR" branch --set-upstream-to="origin/$(BRANCH)" "$(BRANCH)"; \
	fi; \
	echo "$(COLOR_YELLOW)Symlinking local dev files...$(COLOR_RESET)"; \
	ln -s "$(CURDIR)/.env" "$$WORKTREE_DIR/.env"; \
	ln -s "$(CURDIR)/secrets" "$$WORKTREE_DIR/secrets"; \
	mkdir -p "$$WORKTREE_DIR/config/dex"; \
	echo "$(COLOR_YELLOW)Configuring git hooks...$(COLOR_RESET)"; \
	git -C "$$WORKTREE_DIR" config core.hooksPath .githooks; \
	echo "$(COLOR_GREEN)✓ Worktree ready$(COLOR_RESET)"; \
	echo ""; \
	echo "  Branch:  $(BRANCH)"; \
	echo "  Path:    $$(cd "$$WORKTREE_DIR" && pwd)"; \
	echo ""; \
	echo "  Next steps:"; \
	echo "    cd $$WORKTREE_DIR && make dev-up"; \
	echo ""

.PHONY: worktree-remove
worktree-remove: ## Remove a sibling worktree (usage: make worktree-remove BRANCH=feature/my-feature [FORCE=1])
	$(if $(BRANCH),,$(error BRANCH is required — usage: make worktree-remove BRANCH=feature/my-feature))
	@SLUG=$$(echo "$(BRANCH)" | tr '/' '-'); \
	WORKTREE_DIR="../keelgate-$$SLUG"; \
	if [ ! -d "$$WORKTREE_DIR" ]; then \
		echo "$(COLOR_YELLOW)⚠ No worktree found at $$WORKTREE_DIR$(COLOR_RESET)"; \
		exit 1; \
	fi; \
	echo "$(COLOR_YELLOW)Removing worktree for branch '$(BRANCH)'...$(COLOR_RESET)"; \
	if [ "$(FORCE)" = "1" ]; then \
		echo "$(COLOR_YELLOW)⚠ FORCE=1 set — uncommitted changes in the worktree will be lost.$(COLOR_RESET)"; \
		git worktree remove "$$WORKTREE_DIR" --force; \
	else \
		git worktree remove "$$WORKTREE_DIR" || { \
			echo "$(COLOR_RED)✗ Worktree has uncommitted changes. Commit or discard them first,$(COLOR_RESET)"; \
			echo "$(COLOR_RED)  or re-run with FORCE=1 to discard them:$(COLOR_RESET)"; \
			echo "$(COLOR_RED)    make worktree-remove BRANCH=$(BRANCH) FORCE=1$(COLOR_RESET)"; \
			exit 1; \
		}; \
	fi; \
	git worktree prune; \
	echo "$(COLOR_GREEN)✓ Worktree removed and refs pruned$(COLOR_RESET)"

.PHONY: worktree-list
worktree-list: ## List all active worktrees
	@git worktree list

.PHONY: install-tools
install-tools: ## Install development tools (golangci-lint, gitleaks, buf, protoc-gen-go)
	@echo "$(COLOR_YELLOW)Installing development tools...$(COLOR_RESET)"
	@mkdir -p "$$(go env GOPATH)/bin"
	@echo "  Installing protoc-gen-go $(PROTOC_GEN_GO_VERSION)..."
	@$(GOCMD) install google.golang.org/protobuf/cmd/protoc-gen-go@$(PROTOC_GEN_GO_VERSION)
	@echo "  Installing protoc-gen-go-grpc $(PROTOC_GEN_GO_GRPC_VERSION)..."
	@$(GOCMD) install google.golang.org/grpc/cmd/protoc-gen-go-grpc@$(PROTOC_GEN_GO_GRPC_VERSION)
	@BUF_INSTALLED=$$(buf --version 2>/dev/null | grep -oE '[0-9]+\.[0-9]+\.[0-9]+' | head -1); \
	if [ "$$BUF_INSTALLED" != "$(BUF_VERSION:v%=%)" ]; then \
		echo "  Installing buf $(BUF_VERSION) (installed: $${BUF_INSTALLED:-none})..."; \
		BUF_OS=$$(uname -s); BUF_ARCH=$$(uname -m); \
		curl -sSfL --retry 3 "https://github.com/bufbuild/buf/releases/download/$(BUF_VERSION)/buf-$${BUF_OS}-$${BUF_ARCH}" \
			-o "$$(go env GOPATH)/bin/buf" && chmod +x "$$(go env GOPATH)/bin/buf"; \
	else \
		echo "  buf $(BUF_VERSION) already installed"; \
	fi
	@LINT_INSTALLED=$$(golangci-lint --version 2>&1 | grep -oE 'v[0-9]+\.[0-9]+\.[0-9]+' | head -1); \
	if [ "$$LINT_INSTALLED" != "$(GOLANGCI_LINT_VERSION)" ]; then \
		echo "  Installing golangci-lint $(GOLANGCI_LINT_VERSION) (installed: $${LINT_INSTALLED:-none})..."; \
		bash scripts/install-golangci-lint.sh $(GOLANGCI_LINT_VERSION) "$$(go env GOPATH)/bin"; \
	else \
		echo "  golangci-lint $(GOLANGCI_LINT_VERSION) already installed"; \
	fi
	@GL_INSTALLED=$$(gitleaks version 2>&1 | grep -oE 'v[0-9]+\.[0-9]+\.[0-9]+' | head -1); \
	if [ "$$GL_INSTALLED" != "$(GITLEAKS_VERSION)" ]; then \
		echo "  Installing gitleaks $(GITLEAKS_VERSION) (installed: $${GL_INSTALLED:-none})..."; \
		GL_TAG=$(GITLEAKS_VERSION); \
		GL_VER=$${GL_TAG#v}; \
		GL_OS=$$(uname -s | tr '[:upper:]' '[:lower:]'); \
		GL_ARCH=$$(uname -m | sed 's/x86_64/x64/;s/aarch64/arm64/'); \
		GL_URL="https://github.com/gitleaks/gitleaks/releases/download/$${GL_TAG}/gitleaks_$${GL_VER}_$${GL_OS}_$${GL_ARCH}.tar.gz"; \
		curl -sSfL "$${GL_URL}" | tar -xz -C $$(go env GOPATH)/bin gitleaks; \
	else \
		echo "  gitleaks $(GITLEAKS_VERSION) already installed"; \
	fi
	@echo "$(COLOR_GREEN)✓ Tools installed$(COLOR_RESET)"
	@case ":$$PATH:" in *":$$(go env GOPATH)/bin:"*) ;; \
		*) echo "$(COLOR_YELLOW)! $$(go env GOPATH)/bin is not on PATH. Add it: export PATH=\"$$(go env GOPATH)/bin:\$$PATH\"$(COLOR_RESET)" ;; esac

.PHONY: proto-gen
proto-gen: ## Generate Go code from proto files (requires buf — run make install-tools first)
	@echo "$(COLOR_YELLOW)Generating proto files...$(COLOR_RESET)"
	@cd backend && buf generate
	@echo "$(COLOR_GREEN)✓ Proto files generated$(COLOR_RESET)"

.PHONY: check-versions
check-versions: ## Verify GO_VERSION matches backend/go.mod
	@GOMOD=$$(awk '$$1 == "go" { print $$2; exit }' backend/go.mod); \
	if [ "$$GOMOD" != "$(GO_VERSION)" ]; then \
		echo "$(COLOR_RED)✗ versions.hcl GO_VERSION=$(GO_VERSION) but backend/go.mod has go $$GOMOD$(COLOR_RESET)"; \
		exit 1; \
	fi
	@echo "$(COLOR_GREEN)✓ GO_VERSION $(GO_VERSION) matches backend/go.mod$(COLOR_RESET)"

.PHONY: check-tool-versions
check-tool-versions: ## Verify installed tool versions match pinned versions in versions.hcl
	@echo "$(COLOR_YELLOW)Checking tool versions...$(COLOR_RESET)"
	@INSTALLED=$$(golangci-lint --version 2>&1 | grep -oE 'v[0-9]+\.[0-9]+\.[0-9]+' | head -1); \
	if [ "$$INSTALLED" = "$(GOLANGCI_LINT_VERSION)" ]; then \
		echo "  $(COLOR_GREEN)✓ golangci-lint $$INSTALLED$(COLOR_RESET)"; \
	else \
		echo "  $(COLOR_YELLOW)⚠ golangci-lint: installed=$${INSTALLED:-none}  expected=$(GOLANGCI_LINT_VERSION) — run: make install-tools$(COLOR_RESET)"; \
	fi
	@INSTALLED=$$(gitleaks version 2>&1 | grep -oE 'v[0-9]+\.[0-9]+\.[0-9]+' | head -1); \
	if [ "$$INSTALLED" = "$(GITLEAKS_VERSION)" ]; then \
		echo "  $(COLOR_GREEN)✓ gitleaks $$INSTALLED$(COLOR_RESET)"; \
	else \
		echo "  $(COLOR_YELLOW)⚠ gitleaks: installed=$${INSTALLED:-none}  expected=$(GITLEAKS_VERSION) — run: make install-tools$(COLOR_RESET)"; \
	fi


.PHONY: tidy
tidy: ## Tidy and verify go.mod dependencies
	@echo "$(COLOR_YELLOW)Tidying dependencies...$(COLOR_RESET)"
	@cd $(BACKEND_DIR) && $(GOMOD) tidy
	@cd $(BACKEND_DIR) && $(GOMOD) verify
	@echo "$(COLOR_GREEN)✓ Dependencies tidied$(COLOR_RESET)"

.PHONY: tidy-check
tidy-check: ## Fail when go.mod or go.sum is not tidy or a module does not verify (make tidy fixes it)
	@cd $(BACKEND_DIR) && $(GOMOD) tidy -diff && $(GOMOD) verify \
	  || { echo "$(COLOR_RED)✗ go.mod is not tidy or a module does not verify, run: make tidy$(COLOR_RESET)"; exit 1; }
	@echo "$(COLOR_GREEN)✓ Dependencies tidy$(COLOR_RESET)"

# ===========================================
# Database Management
# ===========================================

.PHONY: db-up
db-up: ## Start the PostgreSQL database (docker-compose)
	@echo "$(COLOR_YELLOW)Starting database...$(COLOR_RESET)"
	@$(COMPOSE) up -d --wait postgres
	@echo "$(COLOR_GREEN)✓ Database started and ready$(COLOR_RESET)"

.PHONY: db-down
db-down: ## Stop the PostgreSQL database
	@echo "$(COLOR_YELLOW)Stopping database...$(COLOR_RESET)"
	@$(COMPOSE) stop postgres
	@echo "$(COLOR_GREEN)✓ Database stopped$(COLOR_RESET)"

.PHONY: db-reset
db-reset: ## DESTRUCTIVE: destroy the Postgres volume and recreate it. Every local database row is lost.
	@echo "$(COLOR_YELLOW)Resetting database...$(COLOR_RESET)"
	@$(COMPOSE) rm -sf postgres
	@docker volume rm -f keelgate_postgres_18_data > /dev/null
	@$(COMPOSE) up -d --wait postgres
	@echo "$(COLOR_GREEN)✓ Database reset complete$(COLOR_RESET)"

.PHONY: db-logs
db-logs: ## Show database logs
	@$(COMPOSE) logs -f postgres

.PHONY: db-shell
db-shell: ## Open a psql shell to the database
	@$(COMPOSE) exec postgres psql -U $${DB_USER:-keelgate} -d $${DB_NAME:-keelgate}

# cmd/migrate embeds every service's migrations and is what the Compose `migrate`
# service runs before the other services start. Locally it
# runs through `go run` against the compose Postgres, whose address is in
# backend/internal/platform/storage/config/local.yaml.
MIGRATE_ENV = APP_ENV=local DB_PASSWORD=$(DB_PASSWORD)
MIGRATE = cd $(BACKEND_DIR) && $(MIGRATE_ENV) $(GOCMD) run ./cmd/migrate

.PHONY: migrate-status
migrate-status: ## Show applied and pending migrations against the local Postgres
	@$(MIGRATE) status

.PHONY: migrate-lint
migrate-lint: ## Check every migration against the content rule (DDL only, own tables, coupled backfills)
	@echo "$(COLOR_YELLOW)Linting migrations...$(COLOR_RESET)"
	@cd $(BACKEND_DIR) && $(GOCMD) run ./cmd/migrate lint
	@echo "$(COLOR_GREEN)✓ Migrations pass the content rule$(COLOR_RESET)"

.PHONY: migrate-create
migrate-create: ## Create a new migration (usage: make migrate-create service=identity name=migration_name)
	@if [ -z "$(name)" ] || [ -z "$(service)" ]; then \
		echo "$(COLOR_YELLOW)Usage: make migrate-create service=<service> name=<migration_name>$(COLOR_RESET)"; \
		echo "$(COLOR_YELLOW)  e.g. make migrate-create service=identity name=add_sessions_index$(COLOR_RESET)"; \
		exit 1; \
	fi
	@cd $(BACKEND_DIR) && $(GOCMD) run ./cmd/migrate create --service $(service) $(name)
	@echo "$(COLOR_GREEN)✓ Migration created in backend/cmd/$(service)/migrations/$(COLOR_RESET)"

# ===========================================
# The local stack: Docker Compose
# ===========================================

# One host, one Compose project. The development overlay adds Dex, glauth, the example tenant
# and the observability stack; the bundle that ships (deploy/compose/compose.yaml) has none of them.
COMPOSE_DIR := deploy/compose
COMPOSE = docker compose --project-directory $(COMPOSE_DIR) --env-file .env \
	-f $(COMPOSE_DIR)/compose.yaml -f $(COMPOSE_DIR)/compose.dev.yaml
export KEELGATE_IMAGE_PREFIX := $(IMAGE_REPOSITORY_PREFIX)
export KEELGATE_TAG := $(IMAGE_TAG)
export KEELGATE_HOST := $(KEELGATE_LOCAL_DOMAIN)
export KEELGATE_UID := $(shell id -u)
export KEELGATE_GID := $(shell id -g)

# Every service the bundle runs. The names are bake targets (docker-bake.hcl, with the `keelgate-`
# prefix) and Compose services.
STACK_SERVICES := identity policy-service inference-gateway egress-gateway tool-gateway skills-service \
	agents triggers events mcp slack-mcp frontend migrate config

# Images the agents control plane starts itself. They are not Compose services.
RUNTIME_IMAGES := keelgate-session-manager keelgate-sandbox-base keelgate-sandbox-go keelgate-sandbox-python \
	keelgate-sandbox-node

.PHONY: images
images: ## Build every image the stack runs (services, session-manager and sandbox images) into the local Docker daemon
	@echo "$(COLOR_YELLOW)Building images [$(DOCKER_BUILD_PLATFORMS)]...$(COLOR_RESET)"
	@REGISTRY=$(IMAGE_REGISTRY) IMAGE_NAMESPACE=$(IMAGE_NAMESPACE) IMAGE_TAG=$(IMAGE_TAG) \
		docker buildx bake -f $(DOCKER_BAKE_FILE) -f versions.hcl --set '*.platform=$(DOCKER_BUILD_PLATFORMS)' --load stack
	@echo "$(COLOR_GREEN)✓ Images built: $(IMAGE_REPOSITORY_PREFIX)*:$(IMAGE_TAG)$(COLOR_RESET)"

.PHONY: software-images
software-images: ## Build the tool images of the software catalogue (TOOLS='keelgate-software-node-24 ...' builds some)
	@REGISTRY=$(IMAGE_REGISTRY) IMAGE_NAMESPACE=$(IMAGE_NAMESPACE) IMAGE_TAG=$(IMAGE_TAG) \
		docker buildx bake -f $(DOCKER_BAKE_FILE) -f versions.hcl --set '*.platform=$(DOCKER_BUILD_PLATFORMS)' --load \
		$(or $(TOOLS),software)

.PHONY: software-test
software-test: ## Try the built tool images as a sandbox runs them (TOOLS='node java/21' tries some)
	@SOFTWARE_PREFIX=$(IMAGE_REPOSITORY_PREFIX) SOFTWARE_TAG=$(IMAGE_TAG) \
		SANDBOX_IMAGE=$(IMAGE_REPOSITORY_PREFIX)sandbox-base:$(IMAGE_TAG) bash scripts/software-test.sh $(TOOLS)

.PHONY: software-update
software-update: ## Refresh the lock files of the tools and the digests of the service images (TOOLS='node' refreshes one)
	@bash scripts/software-update.sh $(TOOLS)

.PHONY: evo-providers
evo-providers: ## Refresh the providers that Add provider lists under Evo Harness (EVO_COMMIT=<sha of evo-harness> moves the pin)
	@python3 -I scripts/evo_providers.py $(EVO_COMMIT)

.PHONY: up
up: env ## Bring up the stack on this machine: build missing images, start Compose, apply deploy/local. Idempotent.
	@if [ ! -f secrets/signing.key ]; then $(MAKE) --no-print-directory gen-signing-key; fi
	@sh deploy/compose/gen-component-credentials.sh secrets
	@$(MAKE) --no-print-directory setup-tls
	@missing=""; for img in $(STACK_SERVICES) session-manager sandbox-base; do \
		docker image inspect "$(IMAGE_REPOSITORY_PREFIX)$$img:$(IMAGE_TAG)" >/dev/null 2>&1 || missing=1; done; \
		if [ -n "$$missing" ]; then $(MAKE) --no-print-directory images || exit $$?; fi
	@echo "$(COLOR_YELLOW)Starting the stack...$(COLOR_RESET)"
	@$(COMPOSE) up -d --wait --remove-orphans
	@echo "$(COLOR_YELLOW)Applying deploy/local (tenants and declared resources)...$(COLOR_RESET)"
	@$(COMPOSE) run --rm config apply /etc/keelgate/declared
	@echo ""
	@echo "$(COLOR_GREEN)✓ keelgate is up$(COLOR_RESET)"
	@echo "  Dashboard:   https://$(KEELGATE_LOCAL_DOMAIN)"
	@echo "  Backend API: https://$(LOCAL_API_HOST)"
	@echo ""
	@echo "$(COLOR_BLUE)Next: 'make auth' for a token, 'make redeploy SERVICE=<name>' to iterate$(COLOR_RESET)"

# The agents control plane labels every container and network it creates, so cleanup finds them
# without a list of names.
.PHONY: down
down: ## Stop the stack and the agent and sandbox containers it started (keeps Postgres and Redis)
	@echo "$(COLOR_YELLOW)Stopping the stack...$(COLOR_RESET)"
	@$(COMPOSE) stop agents >/dev/null 2>&1 || true # it would replace the containers removed next
	@docker ps -aq --filter label=keelgate.managed=true | xargs -r docker rm -f >/dev/null
	@$(COMPOSE) down --remove-orphans
	@echo "$(COLOR_GREEN)✓ Stack stopped$(COLOR_RESET)"

.PHONY: reset
reset: ## DESTRUCTIVE: stop the stack and delete every volume (database, Redis, run and sandbox volumes), then bring it up again
	@$(COMPOSE) stop agents >/dev/null 2>&1 || true # it would replace the containers removed next
	@docker ps -aq --filter label=keelgate.managed=true | xargs -r docker rm -f >/dev/null
	@$(COMPOSE) down -v --remove-orphans
	@docker volume ls -q --filter name='^kg-' | xargs -r docker volume rm >/dev/null
	@docker network ls -q --filter label=keelgate.managed=true | xargs -r docker network rm >/dev/null
	@$(MAKE) --no-print-directory up

# The commands of deploy/compose/Makefile, on the stack with the development overlay. The passphrase is typed, or read from
# the file KEELGATE_BACKUP_PASSPHRASE_FILE names.
BACKUP = COMPOSE_FILE=compose.yaml:compose.dev.yaml COMPOSE_ENV_FILES=../../.env $(COMPOSE_DIR)/backup.sh

.PHONY: backup
backup: ## Write an encrypted backup of the install to deploy/compose/backups, and keep the last 7
	@$(BACKUP) backup

.PHONY: restore
restore: ## Restore FILE=<backup>. REPLACE=1 replaces the data of this install, LOST_KEYS=1 goes on without the old encryption keys
	@$(BACKUP) restore "$(FILE)" $(if $(REPLACE),--replace) $(if $(LOST_KEYS),--lost-keys)

.PHONY: logs
logs: ## Follow the logs of the stack (SERVICE=<name> narrows it to one service)
	@$(COMPOSE) logs -f --tail=100 $(SERVICE)

.PHONY: ps
ps: ## List the stack's services and the agent and sandbox containers
	@$(COMPOSE) ps
	@docker ps --filter label=keelgate.managed=true --format 'table {{.Names}}\t{{.Status}}\t{{.Label "keelgate.tenant"}}\t{{.Label "keelgate.kind"}}'

# `make redeploy SERVICE=identity` rebuilds one image and recreates its container. A service that
# the agents control plane starts (session-manager, sandbox images) only needs the build: the
# next container it starts uses the new image.
.PHONY: redeploy
redeploy: ## Rebuild one service and recreate its container. SERVICE=<name> is required (see: make redeploy-list)
	@[ -n "$(SERVICE)" ] || { echo "$(COLOR_RED)✗ SERVICE=<name> is required. Run: make redeploy-list$(COLOR_RESET)"; exit 1; }
	@REGISTRY=$(IMAGE_REGISTRY) IMAGE_NAMESPACE=$(IMAGE_NAMESPACE) IMAGE_TAG=$(IMAGE_TAG) \
		docker buildx bake -f $(DOCKER_BAKE_FILE) -f versions.hcl --set '*.platform=$(DOCKER_BUILD_PLATFORMS)' --load keelgate-$(SERVICE)
	@if echo " $(STACK_SERVICES) " | grep -q " $(SERVICE) "; then \
		$(COMPOSE) up -d --no-deps --force-recreate $(patsubst config,config-sync,$(SERVICE)); \
	else \
		echo "$(COLOR_BLUE)ℹ $(SERVICE) is started by keelgate-agents; the next container uses the new image$(COLOR_RESET)"; \
	fi

.PHONY: redeploy-list
redeploy-list: ## List every service `make redeploy` knows
	@echo "Stack services:  $(STACK_SERVICES)"
	@echo "Runtime images:  $(patsubst keelgate-%,%,$(RUNTIME_IMAGES))"

.PHONY: auth
auth: ## Authenticate with the Device Authorization Grant (token in /tmp/keelgate_credentials.json)
	@chmod +x scripts/auth-device.sh
	@./scripts/auth-device.sh --api-base "https://$(LOCAL_API_HOST)/api/v1" \
		--tenant-id "$${KEELGATE_TENANT_ID:-$(or $(tenant),example)}"

.PHONY: auth-refresh
auth-refresh: ## Refresh the access token in /tmp/keelgate_credentials.json
	@chmod +x scripts/auth-refresh.sh
	@./scripts/auth-refresh.sh --api-base "https://$(LOCAL_API_HOST)/api/v1" \
		--tenant-id "$${KEELGATE_TENANT_ID:-$(or $(tenant),example)}"

.PHONY: grafana
grafana: ## Print the local Grafana address (the development overlay runs it)
	@echo "http://localhost:3000"

# compose.yaml requires the keys that .env.example leaves empty. Each gets a stand-in here, which also
# goes before the value of a real .env. A required key that .env.example does not name still fails.
.PHONY: bundle
bundle: ## Validate the shipped Compose bundle (deploy/compose/compose.yaml) without the development overlay
	@env $$(sed -n 's/^\([A-Z][A-Z0-9_]*\)=$$/\1=stand-in/p' $(COMPOSE_DIR)/.env.example) \
		docker compose --project-directory $(COMPOSE_DIR) --env-file $(COMPOSE_DIR)/.env.example -f $(COMPOSE_DIR)/compose.yaml config --quiet
	@echo "$(COLOR_GREEN)✓ deploy/compose/compose.yaml is valid$(COLOR_RESET)"

# ===========================================
# Image bake (CI / multi-arch publishing)
# ===========================================

.PHONY: docker-bake-build
docker-bake-build: ## Build images via docker buildx bake and load them into the local Docker daemon
	@echo "$(COLOR_YELLOW)Building $(BACKEND_IMAGE_GROUP) from $(DOCKER_BAKE_FILE) with tags $(IMAGE_REPOSITORY_PREFIX)*:$(IMAGE_TAG) [$(DOCKER_BUILD_PLATFORMS)]...$(COLOR_RESET)"
	@REGISTRY=$(IMAGE_REGISTRY) IMAGE_NAMESPACE=$(IMAGE_NAMESPACE) IMAGE_TAG=$(IMAGE_TAG) \
		docker buildx bake -f $(DOCKER_BAKE_FILE) -f versions.hcl \
			--set '*.platform=$(DOCKER_BUILD_PLATFORMS)' \
			--load $(BACKEND_IMAGE_GROUP)
	@echo "$(COLOR_GREEN)✓ Built images with tags $(IMAGE_REPOSITORY_PREFIX)*:$(IMAGE_TAG)$(COLOR_RESET)"

.PHONY: docker-bake-push
docker-bake-push: ## Build and push images via docker buildx bake (defaults to GHCR)
	@echo "$(COLOR_YELLOW)Publishing $(BACKEND_IMAGE_GROUP) from $(DOCKER_BAKE_FILE) to $(IMAGE_REPOSITORY_PREFIX)*:$(IMAGE_TAG) [$(DOCKER_PUSH_PLATFORMS)]...$(COLOR_RESET)"
	@REGISTRY=$(IMAGE_REGISTRY) IMAGE_NAMESPACE=$(IMAGE_NAMESPACE) IMAGE_TAG=$(IMAGE_TAG) \
		docker buildx bake -f $(DOCKER_BAKE_FILE) -f versions.hcl \
			--set '*.platform=$(DOCKER_PUSH_PLATFORMS)' \
			--push $(BACKEND_IMAGE_GROUP)
	@echo "$(COLOR_GREEN)✓ Published images to $(IMAGE_REPOSITORY_PREFIX)*:$(IMAGE_TAG)$(COLOR_RESET)"

.PHONY: prune
prune: ## Prune dangling Docker images and cap the BuildKit cache at 5 GB
	@echo "$(COLOR_YELLOW)Pruning dangling images...$(COLOR_RESET)"
	@docker image prune -f
	@echo "$(COLOR_YELLOW)Pruning BuildKit cache (keeping ≤5 GB)...$(COLOR_RESET)"
	@docker buildx prune -f --keep-storage 5GB
	@echo "$(COLOR_GREEN)✓ Pruned$(COLOR_RESET)"

# ===========================================
# Development Workflow
# ===========================================

.PHONY: build-backend
build-backend: proto-gen ## Build every cmd/ binary to .bin (runs proto-gen first)
	@echo "$(COLOR_YELLOW)Building service binaries...$(COLOR_RESET)"
	@mkdir -p $(BINARY_DIR)
	@for dir in $(BACKEND_DIR)/cmd/*/; do \
		name=$$(basename "$$dir"); \
		[ -f "$$dir/main.go" ] || continue; \
		(cd $(BACKEND_DIR) && $(GOBUILD) -o "../$(BINARY_DIR)/keelgate-$${name#keelgate-}" "./cmd/$$name") || exit 1; \
	done

# ===========================================
# Testing & Quality
# ===========================================

.PHONY: test-integration
test-integration: auth-refresh ## Authz tests against the running stack (make up, make auth first). Not run by CI or `make check`.
	@echo "$(COLOR_YELLOW)Running integration tests...$(COLOR_RESET)"
	@cd $(BACKEND_DIR) && $(GOTEST) -v -race -timeout=5m -tags=integration ./...
	@echo "$(COLOR_GREEN)✓ Integration tests passed$(COLOR_RESET)"

.PHONY: test-postgres
test-postgres: ## Postgres-backed repository tests against the keelgate_test database on the local Postgres. Needs the compose Postgres up. Not run by CI or `make check`.
	@# A separate database keeps the stack's queue workers from claiming the tests' rows.
	@$(COMPOSE) exec -T postgres psql -U $(DB_USER) -d postgres -tAc "SELECT 1 FROM pg_database WHERE datname='keelgate_test'" | grep -q 1 || \
		$(COMPOSE) exec -T postgres createdb -U $(DB_USER) keelgate_test
	@cd $(BACKEND_DIR) && APP_ENV=test DB_PASSWORD=$(DB_PASSWORD) $(GOCMD) run ./cmd/migrate up
	@echo "$(COLOR_YELLOW)Running Postgres-backed repository tests...$(COLOR_RESET)"
	@# One package at a time: the event relay test asserts a gapless seq, which another package's event cleanup breaks.
	@cd $(BACKEND_DIR) && KEELGATE_TEST_DB_URL="postgres://$(DB_USER):$(DB_PASSWORD)@$(DB_HOST):$(DB_PORT)/keelgate_test?sslmode=disable" $(GOTEST) -race -p 1 -timeout=5m ./... -run Postgres

.PHONY: test
test: ## Run unit tests with coverage (no containers required)
	@echo "$(COLOR_YELLOW)Running tests...$(COLOR_RESET)"
	@cd $(BACKEND_DIR) && $(GOTEST) -race -timeout=5m -coverprofile=coverage.out -covermode=atomic $(GOTEST_FLAGS) ./...
	@echo ""
	@echo "$(COLOR_BOLD)Total coverage:$(COLOR_RESET)"
	@cd $(BACKEND_DIR) && $(GOCMD) tool cover -func=coverage.out | tail -n 1

# The packages test-fast runs. make check passes the packages that hold a changed file.
GOTEST_PKGS ?= ./...

.PHONY: test-fast
test-fast: ## Run the unit tests of GOTEST_PKGS (default ./...) without -race or coverage (make check)
	@# go list drops a deleted folder and a folder whose files the build tags exclude.
	@cd $(BACKEND_DIR) && pkgs=$$($(GOCMD) list -e -f '{{if or .GoFiles .TestGoFiles .XTestGoFiles}}{{.ImportPath}}{{end}}' $(GOTEST_PKGS)) && \
	if [ -z "$(GOTEST_PKGS)" ] || [ -z "$$pkgs" ]; then echo "No changed Go packages to test"; \
	else $(GOTEST) -timeout=5m $(GOTEST_FLAGS) $$pkgs; fi

.PHONY: test-verbose
test-verbose: ## Run tests with verbose output
	@echo "$(COLOR_YELLOW)Running tests (verbose)...$(COLOR_RESET)"
	@cd $(BACKEND_DIR) && $(GOTEST) -v -race -timeout=5m -coverprofile=coverage.out -covermode=atomic ./...
	@echo ""
	@echo "$(COLOR_BOLD)Coverage report:$(COLOR_RESET)"
	@cd $(BACKEND_DIR) && $(GOCMD) tool cover -func=coverage.out

.PHONY: test-quiet
test-quiet: ## Run tests with minimal output (CI/agent-friendly)
	@echo "$(COLOR_YELLOW)Running tests (quiet mode)...$(COLOR_RESET)"
	@cd $(BACKEND_DIR) && $(GOTEST) -race -timeout=5m -coverprofile=coverage.out -covermode=atomic ./... 2>&1 | \
		grep -E '(PASS|FAIL|coverage:|^ok|^FAIL)' || true
	@echo ""
	@cd $(BACKEND_DIR) && $(GOCMD) tool cover -func=coverage.out | tail -n 1

.PHONY: test-coverage
test-coverage: test ## Run tests and generate HTML coverage report
	@cd $(BACKEND_DIR) && $(GOCMD) tool cover -html=coverage.out -o coverage.html
	@echo "$(COLOR_GREEN)✓ Coverage report: backend/coverage.html$(COLOR_RESET)"

.PHONY: factory-check
factory-check: ## Test the factory's flow script and hold its triggers to its stages (needs python3 with PyYAML)
	@python3 -m unittest discover -s factory

.PHONY: docs-check
docs-check: ## Check docs for drift (broken links, missing index entries, dead make targets, hardcoded counts)
	@# Inputs: every Markdown file, the Makefile, the shell scripts, the diagrams, the name of every file (link targets)
	@# and the backend/cmd folders, which may hold only ignored files.
	@scripts/check-cache.sh docs-check "$$(node --version)" '*.md Makefile scripts/*.sh docs/diagrams tools/diagrams' '.' -- \
	  sh -c 'bash scripts/docs/check-docs.sh && node tools/diagrams/check.mjs'

.PHONY: diagrams
diagrams: ## Export architecture diagrams (docs/diagrams/*.html -> *.svg)
	@cd tools/diagrams && node export.mjs

.PHONY: secrets
secrets: ## Scan for secrets and leaked credentials (gitleaks)
	@echo "$(COLOR_YELLOW)Scanning for secrets...$(COLOR_RESET)"
	@# Inputs: every commit on every ref (gitleaks scans git log --all), .gitleaks.toml, .gitleaksignore and the gitleaks version.
	@if command -v gitleaks > /dev/null; then \
		scripts/check-cache.sh secrets "$$(gitleaks version) $$(git rev-parse HEAD) $$(git show-ref -s | shasum)" '.gitleaks.toml .gitleaksignore' '' -- \
		  gitleaks detect --source . --config .gitleaks.toml --redact || exit 1; \
		echo "$(COLOR_GREEN)✓ No secrets detected$(COLOR_RESET)"; \
	else \
		echo "$(COLOR_YELLOW)gitleaks not installed. Run 'make install-tools'$(COLOR_RESET)"; \
		exit 1; \
	fi

.PHONY: lint
lint: ## Run golangci-lint
	@echo "$(COLOR_YELLOW)Running linters...$(COLOR_RESET)"
	@# Concurrent agents otherwise fail on golangci-lint's machine-wide lock.
	@# The analysis cache ignores edits to the ruleguard rules. Each version of the rules gets its own cache.
	@if command -v golangci-lint > /dev/null; then \
		cache=$${GOLANGCI_LINT_CACHE:-$$(dirname "$$($(GOCMD) env GOCACHE)")/golangci-lint}/rules-$$(cat rules/*.go | shasum | cut -c1-12); \
		if cd $(BACKEND_DIR) && GOLANGCI_LINT_CACHE=$$cache $(GOLINT) run --allow-parallel-runners ./...; then \
			echo "$(COLOR_GREEN)✓ Linting passed$(COLOR_RESET)"; \
		else \
			echo "$(COLOR_RESET)"; \
			exit 1; \
		fi \
	else \
		echo "$(COLOR_YELLOW)golangci-lint not installed. Run 'make install-tools'$(COLOR_RESET)"; \
		exit 1; \
	fi

.PHONY: fmt
fmt: ## Format code with gofmt
	@echo "$(COLOR_YELLOW)Formatting code...$(COLOR_RESET)"
	@$(GOFMT) -s -w $(BACKEND_DIR)
	@cd $(BACKEND_DIR) && $(GOCMD) fmt ./...
	@echo "$(COLOR_GREEN)✓ Code formatted$(COLOR_RESET)"

.PHONY: fmt-check
fmt-check: ## Fail when a Go file is not gofmt -s formatted (make fmt fixes it)
	@files=$$($(GOFMT) -s -l $(BACKEND_DIR)) && [ -z "$$files" ] \
	  || { echo "$(COLOR_RED)✗ not formatted, run: make fmt$(COLOR_RESET)"; echo "$$files"; exit 1; }
	@echo "$(COLOR_GREEN)✓ Code formatted$(COLOR_RESET)"

.PHONY: vet
vet: ## Run go vet
	@echo "$(COLOR_YELLOW)Running go vet...$(COLOR_RESET)"
	@cd $(BACKEND_DIR) && $(GOCMD) vet ./...
	@echo "$(COLOR_GREEN)✓ Vet passed$(COLOR_RESET)"

# Style-only rewrites kept off so the Go 1.27 bump stays small: embedlit (flattens
# embedded-struct literals), slicesbackward and errorsastype.
GOFIX_FLAGS := -embedlit=false -slicesbackward=false -errorsastype=false

.PHONY: fix
fix: ## Run go fix
	@echo "$(COLOR_YELLOW)Running go fix...$(COLOR_RESET)"
	@cd $(BACKEND_DIR) && $(GOCMD) fix $(GOFIX_FLAGS) ./...
	@echo "$(COLOR_GREEN)✓ Fixes applied$(COLOR_RESET)"

.PHONY: fix-check
fix-check: ## Fail when go fix would change a file (make fix applies it)
	@cd $(BACKEND_DIR) && $(GOCMD) fix -diff $(GOFIX_FLAGS) ./... \
	  || { echo "$(COLOR_RED)✗ go fix has changes or the code does not build, run: make fix$(COLOR_RESET)"; exit 1; }
	@echo "$(COLOR_GREEN)✓ No go fix changes$(COLOR_RESET)"

# ===========================================
# Frontend
# ===========================================

# Seconds before a Corepack registry call is abandoned in frontend-install.
COREPACK_TIMEOUT ?= 60
# GNU timeout, or gtimeout from Homebrew coreutils on macOS. Empty when neither exists.
TIMEOUT_CMD ?= $(shell command -v timeout 2>/dev/null || command -v gtimeout 2>/dev/null)

.PHONY: frontend-install
frontend-install: ## Install frontend dependencies (enforces nvm + Node LTS + pnpm, idempotent)
	@echo "$(COLOR_YELLOW)Setting up frontend environment...$(COLOR_RESET)"
	@# ── 1. Enforce nvm ────────────────────────────────────────────────────────
	@export NVM_DIR="$${NVM_DIR:-$$HOME/.nvm}"; \
	export COREPACK_ENABLE_DOWNLOAD_PROMPT=0; \
	if [ ! -f "$$NVM_DIR/nvm.sh" ]; then \
		echo "$(COLOR_RED)✗ nvm not found at $$NVM_DIR$(COLOR_RESET)"; \
		echo "  Install nvm: https://github.com/nvm-sh/nvm"; \
		exit 1; \
	fi; \
	. "$$NVM_DIR/nvm.sh"; \
	echo "  Ensuring Node LTS via nvm (skipped if already installed)..."; \
	nvm install $(NODE_VERSION); \
	nvm use $(NODE_VERSION); \
	if [ -z "$(TIMEOUT_CMD)" ]; then \
		echo "$(COLOR_RED)✗ Neither timeout nor gtimeout found on PATH$(COLOR_RESET)"; \
		echo "  On macOS run: brew install coreutils"; \
		exit 1; \
	fi; \
	echo "  Enabling Corepack..."; \
	corepack enable; \
	if $(TIMEOUT_CMD) $(COREPACK_TIMEOUT) pnpm --version | grep -q "^$(PNPM_VERSION)$$"; then \
		echo "  pnpm $(PNPM_VERSION) already installed — skipping"; \
	else \
		echo "  Installing pnpm $(PNPM_VERSION) via Corepack..."; \
		$(TIMEOUT_CMD) $(COREPACK_TIMEOUT) corepack install -g pnpm@$(PNPM_VERSION); rc=$$?; \
		if [ $$rc -eq 124 ]; then \
			echo "$(COLOR_RED)✗ Timed out after $(COREPACK_TIMEOUT)s reaching $${COREPACK_NPM_REGISTRY:-https://registry.npmjs.org}$(COLOR_RESET)"; \
			echo "  Check network, DNS and proxy settings (HTTPS_PROXY, COREPACK_NPM_REGISTRY)."; \
			exit 1; \
		elif [ $$rc -ne 0 ]; then \
			echo "$(COLOR_RED)✗ Corepack failed with exit code $$rc (not a timeout)$(COLOR_RESET)"; \
			exit 1; \
		fi; \
	fi; \
	cd $(FRONTEND_DIR) && pnpm install $(if $(CI),--frozen-lockfile,)
	@echo "$(COLOR_GREEN)✓ Frontend dependencies installed$(COLOR_RESET)"

.PHONY: frontend-build
frontend-build: ## Build the frontend for production
	@echo "$(COLOR_YELLOW)Building frontend...$(COLOR_RESET)"
	@if [ ! -f .env ]; then \
		echo "$(COLOR_RED)✗ .env not found. Run 'make setup' (or 'make env') first.$(COLOR_RESET)"; \
		exit 1; \
	fi
	@set -a && . ./.env && set +a && cd $(FRONTEND_DIR) && pnpm build
	@echo "$(COLOR_GREEN)✓ Frontend built$(COLOR_RESET)"

.PHONY: frontend-lint
frontend-lint: ## Lint the frontend (eslint)
	@echo "$(COLOR_YELLOW)Linting frontend...$(COLOR_RESET)"
	@# Inputs: every file in frontend/ that git sees, and FRONTEND_IGNORED_INPUTS.
	@# ESLint's own cache keys on absolute paths and stays per clone. Its key hashes the local rules, which it misses.
	@scripts/check-cache.sh frontend-lint "$(FRONTEND_IGNORED_INPUTS)" $(FRONTEND_DIR) '' -- sh -c 'cd $(FRONTEND_DIR) && \
	  key=$$(cat eslint.config.mjs eslint/*.mjs eslint/rules/*.mjs pnpm-lock.yaml | shasum | cut -c1-12) && \
	  pnpm lint --cache --cache-location node_modules/.cache/eslint/$$key/'
	@echo "$(COLOR_GREEN)✓ Frontend lint passed$(COLOR_RESET)"

.PHONY: frontend-type-check
frontend-type-check: ## Type-check the frontend and, under its own strict flags, the Hades package (tsc --noEmit)
	@echo "$(COLOR_YELLOW)Type-checking frontend...$(COLOR_RESET)"
	@# Inputs: every file in frontend/ and FRONTEND_IGNORED_INPUTS. tsbuildinfo stores relative paths and stays per clone.
	@# The app tsconfig is already incremental. Hades opts in here; its published tsconfig stays unchanged.
	@scripts/check-cache.sh frontend-type-check "$(FRONTEND_IGNORED_INPUTS)" $(FRONTEND_DIR) '' -- sh -c 'cd $(FRONTEND_DIR) && \
	  pnpm type-check && \
	  pnpm --filter @keelgate/hades run type-check --incremental --tsBuildInfoFile node_modules/.cache/tsc/hades.tsbuildinfo'
	@echo "$(COLOR_GREEN)✓ Frontend type-check passed$(COLOR_RESET)"

.PHONY: frontend-fmt
frontend-fmt: ## Format frontend code (prettier --write locally, --check in CI)
	@echo "$(COLOR_YELLOW)Formatting frontend...$(COLOR_RESET)"
	@cd $(FRONTEND_DIR) && pnpm exec prettier $(if $(CI),--check,--write) .
	@echo "$(COLOR_GREEN)✓ Frontend formatting OK$(COLOR_RESET)"

.PHONY: frontend-fmt-check
frontend-fmt-check: ## Fail when a frontend file is not Prettier formatted (make frontend-fmt fixes it)
	@cd $(FRONTEND_DIR) && pnpm exec prettier --check --cache --log-level warn . \
	  || { echo "$(COLOR_RED)✗ not formatted, run: make frontend-fmt$(COLOR_RESET)"; exit 1; }
	@echo "$(COLOR_GREEN)✓ Frontend formatting OK$(COLOR_RESET)"

.PHONY: frontend-test-unit
frontend-test-unit: ## Run frontend unit tests (Hades first, then app)
	@echo "$(COLOR_YELLOW)Running frontend unit tests...$(COLOR_RESET)"
	@cd $(FRONTEND_DIR) && pnpm --filter @keelgate/hades run test:unit $(VITEST_FLAGS)
	@cd $(FRONTEND_DIR) && pnpm run test:unit $(VITEST_FLAGS)
	@echo "$(COLOR_GREEN)✓ Frontend unit tests passed$(COLOR_RESET)"

.PHONY: frontend-test-integration
frontend-test-integration: ## Run frontend integration tests (MSW + jsdom)
	@echo "$(COLOR_YELLOW)Running frontend integration tests...$(COLOR_RESET)"
	@cd $(FRONTEND_DIR) && pnpm run test:integration $(VITEST_FLAGS)
	@echo "$(COLOR_GREEN)✓ Frontend integration tests passed$(COLOR_RESET)"

.PHONY: frontend-test-hades
frontend-test-hades: ## Run Hades component unit tests in isolation (happy-dom)
	@echo "$(COLOR_YELLOW)Running Hades unit tests...$(COLOR_RESET)"
	@cd $(FRONTEND_DIR) && pnpm --filter @keelgate/hades run test:unit
	@echo "$(COLOR_GREEN)✓ Hades unit tests passed$(COLOR_RESET)"

# ─── Hades versioning ────────────────────────────────────────────────────────
# Scripts are TypeScript that Node runs directly.

HADES_DIR := $(FRONTEND_DIR)/src/packages/hades
HADES_NODE := node --disable-warning=ExperimentalWarning --disable-warning=MODULE_TYPELESS_PACKAGE_JSON

.PHONY: hades-manifest
hades-manifest: ## Regenerate the Hades theme surface manifest (manifest.json), theme.schema.json from tokens.css and surface.ts
	@cd $(HADES_DIR) && $(HADES_NODE) scripts/manifest.ts

.PHONY: hades-manifest-check
hades-manifest-check: ## Verify manifest.json and theme.schema.json are what tokens.css and surface.ts generate
	@cd $(HADES_DIR) && $(HADES_NODE) scripts/manifest.ts --check

.PHONY: hades-check
hades-check: hades-manifest-check ## Hades manifest sync (part of make check for frontend changes)

.PHONY: hades-smoke
hades-smoke: ## Pack Hades and build a throwaway Vite consumer from the tarball: the release workflow's smoke build, run locally (needs network)
	@echo "$(COLOR_YELLOW)Packing @keelgate/hades...$(COLOR_RESET)"
	@dest=$$(mktemp -d "$${TMPDIR:-/tmp}/hades-pack.XXXXXX") && \
	trap 'rm -rf "$$dest"' EXIT && \
	cd $(FRONTEND_DIR) && pnpm --filter @keelgate/hades pack --pack-destination "$$dest" >/dev/null && \
	cd $(CURDIR) && bash .github/scripts/hades-smoke-build.sh "$$dest/keelgate-hades-$$(jq -r .version $(HADES_DIR)/package.json).tgz"
	@echo "$(COLOR_GREEN)✓ Hades smoke build passed$(COLOR_RESET)"

.PHONY: frontend-test-e2e
frontend-test-e2e: ## Run frontend E2E tests (Playwright + Chromium, spins up Next.js dev server)
	@echo "$(COLOR_YELLOW)Running frontend E2E tests...$(COLOR_RESET)"
	@cd $(FRONTEND_DIR) && pnpm run test:e2e
	@echo "$(COLOR_GREEN)✓ Frontend E2E tests passed$(COLOR_RESET)"

.PHONY: frontend-test
frontend-test: frontend-test-unit frontend-test-integration ## Run all frontend tests (unit + integration; use frontend-test-e2e for Playwright)

.PHONY: frontend-check
frontend-check: frontend-lint frontend-type-check frontend-fmt-check frontend-test ## Run all frontend checks (eslint + tsc + prettier --check + tests)

.PHONY: frontend-clean
frontend-clean: ## Remove frontend build artifacts and installed dependencies
	@echo "$(COLOR_YELLOW)Cleaning frontend...$(COLOR_RESET)"
	@rm -rf $(FRONTEND_DIR)/.next $(FRONTEND_DIR)/node_modules
	@echo "$(COLOR_GREEN)✓ Frontend cleaned$(COLOR_RESET)"

.PHONY: frontend-storybook
frontend-storybook: ## Start Storybook — Hades + App/Shared components (port 6006)
	@echo "$(COLOR_YELLOW)Starting Storybook...$(COLOR_RESET)"
	@cd $(FRONTEND_DIR) && pnpm storybook

.PHONY: frontend-storybook-build
frontend-storybook-build: ## Build Storybook as a static site
	@echo "$(COLOR_YELLOW)Building Storybook...$(COLOR_RESET)"
	@cd $(FRONTEND_DIR) && pnpm build-storybook
	@echo "$(COLOR_GREEN)✓ Storybook built$(COLOR_RESET)"

.PHONY: frontend-storybook-hades
frontend-storybook-hades: ## Start Hades-isolated Storybook (Hades package only, port 6006)
	@echo "$(COLOR_YELLOW)Starting Hades-isolated Storybook...$(COLOR_RESET)"
	@cd $(FRONTEND_DIR) && pnpm --filter @keelgate/hades storybook

# ===========================================
# Cleanup
# ===========================================

.PHONY: clean
clean: ## Clean build artifacts and temporary files
	@echo "$(COLOR_YELLOW)Cleaning build artifacts...$(COLOR_RESET)"
	@rm -rf $(BINARY_DIR)
	@cd $(BACKEND_DIR) && $(GOCLEAN)
	@cd $(BACKEND_DIR) && rm -f coverage.out coverage.html
	@echo "$(COLOR_GREEN)✓ Clean complete$(COLOR_RESET)"

.PHONY: clean-all
clean-all: clean ## DESTRUCTIVE: clean build artifacts and delete the Docker Compose volumes. Every local database row and registry image is lost.
	@echo "$(COLOR_YELLOW)Cleaning all artifacts and stopping services...$(COLOR_RESET)"
	@$(COMPOSE) down -v
	@echo "$(COLOR_GREEN)✓ All clean$(COLOR_RESET)"

# ===========================================
# Identity & Auth
# ===========================================

.PHONY: setup-tls
setup-tls: ## Generate a locally-trusted TLS cert for KEELGATE_LOCAL_DOMAIN and its subdomains (mkcert, or an openssl CA on Linux without it). Restart Dex after regenerating: make down up
	@chmod +x scripts/setup-tls.sh
	@bash scripts/setup-tls.sh

.PHONY: gen-session-secret
gen-session-secret: ## Print a BFF_SESSION_SECRET for .env (32+ chars, never written to disk)
	@openssl rand -base64 32

.PHONY: gen-signing-key
gen-signing-key: ## Write a 4096-bit RSA signing key to secrets/signing.key
	@mkdir -p secrets
	@openssl genrsa -out secrets/signing.key 4096 2>/dev/null
	@# The identity container reads it as another user, so the file is world-readable and the 700 directory keeps others out.
	@chmod 700 secrets && chmod 644 secrets/signing.key
	@echo ""
	@echo "$(COLOR_GREEN)✓ Key written to secrets/signing.key (in the mode 700 secrets directory)$(COLOR_RESET)"
	@echo ""
	@echo "Make sure your .env contains:"
	@echo ""
	@echo "  KEELGATE_TOKEN_SIGNING_KEY_FILE=secrets/signing.key"
	@echo ""

# ===========================================
# Convenience Targets
# ===========================================

.PHONY: deadcode
deadcode: ## Report Go functions no main package can reach
	@# Inputs: backend Go files, go.mod, go.sum, the script, DEADCODE_VERSION and the Go toolchain version.
	@scripts/check-cache.sh deadcode "$(DEADCODE_VERSION) $$(cd $(BACKEND_DIR) && $(GOCMD) version)" \
	  'backend/*.go backend/go.mod backend/go.sum scripts/check-deadcode.sh' '' -- \
	  env DEADCODE_VERSION=$(DEADCODE_VERSION) ./scripts/check-deadcode.sh

GENERATED := backend/internal/credentials/adapters/githubapp/routes_gen.go

.PHONY: generate
generate: ## Regenerate the GitHub route table
	@cd backend && go run ./internal/credentials/adapters/githubapp/gen

.PHONY: generate-check
generate-check: generate ## Fail if the generated route table is out of date
	@git diff --exit-code -- $(GENERATED) \
	  && test -z "$$(git ls-files --others --exclude-standard -- $(GENERATED))" \
	  || { echo "$(COLOR_RED)✗ generated code out of date, run: make generate$(COLOR_RESET)"; exit 1; }

# The check groups. scripts/check-scope.sh decides which groups a change needs.
# make check runs the commit tier: CHECK_BACKEND tests only the changed packages, without -race.
# fix-check, deadcode and the -race test of every package run in CI and make check-all.
CHECK_BACKEND := tidy-check generate-check fmt-check vet lint brand-tags-check migrate-lint test-fast
CHECK_BACKEND_ALL := tidy-check generate-check fmt-check vet fix-check lint brand-tags-check migrate-lint test deadcode
CHECK_DOCS := docs-check
CHECK_FRONTEND := hades-check frontend-check

# GOMAXPROCS for the checks. Concurrent checks must not starve the machine.
# Above about six, golangci-lint and go vet get no faster and use several times the CPU.
CHECK_CPUS ?= 6
CHECK_RUN = GOMAXPROCS=$(CHECK_CPUS) $(MAKE) --no-print-directory -j2 check-lanes

.PHONY: check
check: ## Run the commit-tier checks for the groups the change touches (backend, docs, frontend); CI runs the full set
	@groups=$$(bash scripts/check-scope.sh) && targets="check-versions secrets" && fe="" && testflags="" && vitest="" && \
	pkgs=./... && for g in $$groups; do case $$g in \
	  backend) targets="$$targets $(CHECK_BACKEND)" ;; \
	  docs) targets="$$targets $(CHECK_DOCS)" ;; \
	  frontend) fe="$(CHECK_FRONTEND)" ;; \
	  uncached) testflags=-count=1 ;; \
	  gotest=*) pkgs=$$(echo "$${g#gotest=}" | tr , ' ') ;; \
	  vitest-changed=*) vitest="--changed=$${g#vitest-changed=}" ;; \
	esac; done && \
	$(CHECK_RUN) GOTEST_FLAGS=$$testflags GOTEST_PKGS="$$pkgs" VITEST_FLAGS=$$vitest LANE_MAIN="$$targets" LANE_FRONTEND="$$fe" && \
	shown=$${groups%% gotest=*} && echo "$(COLOR_GREEN)✓ Checks passed:$${shown%% vitest-changed=*}$(COLOR_RESET)"

.PHONY: check-all
check-all: ## Run every check, whatever the change touches, with no cached results
	@CHECK_CACHE=off $(CHECK_RUN) GOTEST_FLAGS=-count=1 LANE_MAIN="check-versions secrets $(CHECK_BACKEND_ALL) $(CHECK_DOCS)" LANE_FRONTEND="$(CHECK_FRONTEND)"
	@echo "$(COLOR_GREEN)✓ All checks passed$(COLOR_RESET)"

# The frontend group uses other tools than the rest and runs beside them: about 30% faster for no extra CPU.
# Each lane runs its targets in order. The frontend lane prints its output when it ends; the lanes never interleave.
.PHONY: check-lanes check-lane-main check-lane-frontend
check-lanes: check-lane-main check-lane-frontend
check-lane-main:
	@$(MAKE) --no-print-directory -j1 $(LANE_MAIN)
check-lane-frontend:
	@[ -z "$(LANE_FRONTEND)" ] || { log=$$(mktemp); $(MAKE) --no-print-directory -j1 $(LANE_FRONTEND) > $$log 2>&1; \
	  rc=$$?; cat $$log; rm -f $$log; exit $$rc; }

.PHONY: brand-tags-check
brand-tags-check: ## Fail when a struct tag in a speaking package names the product (ruleguard cannot match tags)
	@go run scripts/check-brand-tags.go && echo "$(COLOR_GREEN)✓ No product name in struct tags$(COLOR_RESET)"

.PHONY: all
all: tidy check build-backend ## Run all quality checks and build

