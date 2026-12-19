.DEFAULT_GOAL := help

STAGES := 01 02 03 04 05 06 07 08 09 10
STAGE_TARGETS := $(addprefix test_stage_,$(STAGES))

.PHONY: help run test test-all $(STAGE_TARGETS)

help:
	@echo "Go KV Store"
	@echo "Usage: make <target>"
	@echo "  help                 Show available commands"
	@echo "  run                  Start the KV server"
	@echo "  test                 Run all tests"
	@echo "  test-all             Run record tests, then stages 01–10 sequentially"
	@echo "  test_stage_01 ... 10  Run one stage's tests (e.g. make test_stage_04)"
	@echo "Stage commands only run matching tests; later-stage tests may not exist yet."

run:
	@go run cmd/kvserver/main.go

test:
	@echo "Running all tests..."
	@go test ./...

test-all:
	@echo "Running record tests..."
	@go test -v ./internal/record
	+@set -e; for stage in $(STAGES); do \
		$(MAKE) test_stage_$$stage; \
	done

$(STAGE_TARGETS): test_stage_%:
	@echo "Running all tests on Stage $*..."
	@go test -run Stage$* -v ./...
