# PayFlow developer entry points. CI runs exactly these targets.
# Tools are version-pinned here and run with `go run pkg@version`, so nothing
# beyond the Go toolchain has to be installed. Override a tool with e.g.
# `make lint GOLANGCI_LINT=golangci-lint` to use a locally installed binary.

BUF_VERSION                := v1.75.0
PROTOC_GEN_GO_VERSION      := v1.36.12
PROTOC_GEN_GO_GRPC_VERSION := v1.6.2
GOLANGCI_LINT_VERSION      := v2.15.0
GOOSE_VERSION              := v3.30.1

BUF           ?= go run github.com/bufbuild/buf/cmd/buf@$(BUF_VERSION)
GOLANGCI_LINT ?= go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)
GOOSE         ?= go run github.com/pressly/goose/v3/cmd/goose@$(GOOSE_VERSION)

# Default matches the PostgreSQL service in docker-compose.yml.
PAYFLOW_DATABASE_URL ?= postgres://payflow:payflow@localhost:5432/payflow?sslmode=disable

TOOLS_BIN := $(CURDIR)/.bin

.PHONY: build test test-integration test-e2e test-e2e-latency lint generate migrate-up migrate-down tools

build:
	go build ./...

test:
	go test ./...

test-integration:
	go test -tags=integration -count=1 ./...

# End-to-end scenarios against the docker compose stack (ADR-0008). Recreates
# the stack from an empty database under its own compose project (payflow-e2e),
# so the demo stack's data is never touched; the ports are fixed, so the suite
# refuses to start while the demo stack is up. PAYFLOW_E2E_REUSE_STACK=1 runs
# against a running stack instead.
test-e2e:
	go test -tags=e2e -count=1 -p 1 -timeout 20m ./test/e2e/...

# The create/read p95 latency scenario (spec §6). Not part of test-e2e: shared
# CI runners are noisy, so CI runs it on a schedule (test-plan §CI placement).
test-e2e-latency:
	PAYFLOW_E2E_LATENCY=1 go test -tags=e2e -count=1 -p 1 -timeout 20m -run TestLatency ./test/e2e/...

lint:
	$(GOLANGCI_LINT) run ./...

# buf calls the protoc plugins from PATH; install the pinned ones into .bin first.
generate: tools
	PATH="$(TOOLS_BIN)$(PATHSEP)$$PATH" $(BUF) lint
	PATH="$(TOOLS_BIN)$(PATHSEP)$$PATH" $(BUF) generate

tools:
	GOBIN="$(TOOLS_BIN)" go install google.golang.org/protobuf/cmd/protoc-gen-go@$(PROTOC_GEN_GO_VERSION)
	GOBIN="$(TOOLS_BIN)" go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@$(PROTOC_GEN_GO_GRPC_VERSION)

migrate-up:
	$(GOOSE) -dir migrations postgres "$(PAYFLOW_DATABASE_URL)" up

# Reverts the most recent migration (run repeatedly to go further back).
migrate-down:
	$(GOOSE) -dir migrations postgres "$(PAYFLOW_DATABASE_URL)" down

ifeq ($(OS),Windows_NT)
PATHSEP := ;
else
PATHSEP := :
endif
