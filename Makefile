# Scenery — unified dev entrypoint.
# NOTE: this environment has no system Go/pnpm/gcc; run
#   bash scripts/bootstrap/toolchain.sh && source scripts/bootstrap/env.sh
# before using any target below.

SHELL := /bin/bash
SERVER_DIR := apps/server
WEB_DIR := apps/web
CONTRACT_DIR := packages/api-contract
BIN_DIR := $(abspath $(SERVER_DIR)/bin)
COVERAGE_DIR := /tmp/opencode/coverage

.PHONY: bootstrap install gen gen-ent gen-types lint test verify smoke build \
        dev-api dev-web run-api coverage deploy-verify clean

bootstrap:
	bash scripts/bootstrap/toolchain.sh

install:
	pnpm install

# --- code generation --------------------------------------------------------
gen: gen-ent gen-types

gen-ent:
	cd $(SERVER_DIR) && go generate ./ent

gen-types:
	node scripts/gen-types.mjs

# --- quality gates ----------------------------------------------------------
lint:
	cd $(SERVER_DIR) && go vet ./...
	pnpm -r lint

test:
	cd $(SERVER_DIR) && go test -race -p 2 -cover ./...

verify: lint test
	cd $(SERVER_DIR) && go build -o $(BIN_DIR)/scenery ./cmd/scenery
	pnpm --filter web typecheck
	pnpm --filter web test
	pnpm --filter web build
	bash scripts/coverage-check.sh
	pnpm --filter api-contract exec redocly lint openapi.yaml

smoke:
	bash scripts/smoke.sh

# --- dev servers ------------------------------------------------------------
dev-api:
	cd $(SERVER_DIR) && go run ./cmd/scenery

dev-web:
	pnpm --filter web dev

run-api: build
	cd $(SERVER_DIR) && ./bin/scenery

# --- build ------------------------------------------------------------------
build:
	cd $(SERVER_DIR) && go build -o $(BIN_DIR)/scenery ./cmd/scenery
	pnpm --filter web build

coverage:
	mkdir -p $(COVERAGE_DIR)
	cd $(SERVER_DIR) && go test -p 2 -coverprofile $(COVERAGE_DIR)/cover.out ./...
	go tool cover -func $(COVERAGE_DIR)/cover.out | tail -1

deploy-verify:
	node scripts/verify-deploy.mjs

clean:
	rm -rf $(BIN_DIR) $(WEB_DIR)/.next $(COVERAGE_DIR)
