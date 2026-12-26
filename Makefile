.DEFAULT_GOAL := help

STAGES := 01 02 03 04 05 06 07 08 09 10
STAGE_TARGETS := $(addprefix test_stage_,$(STAGES))

.PHONY: help run test test-race test-all record-fixture $(STAGE_TARGETS)

tidy:
	go fmt ./...
	go vet ./...

help:
	@echo "Go KV Store"
	@echo "Usage: make <target>"
	@echo "  help                 Show available commands"
	@echo "  run                  Start the KV server"
	@echo "  test                 Run all tests"
	@echo "  test-race            Run all tests with the race detector, uncached"
	@echo "  test-all             Run record tests, then stages 01–10 sequentially"
	@echo "  test_stage_01 ... 10  Run one stage's tests (e.g. make test_stage_04)"
	@echo "  record-fixture       Print a Go fixture: KIND=0 KEY='guest:25' VALUE='Ayu'"
	@echo "Stage commands only run matching tests; later-stage tests may not exist yet."

run:
	@go run cmd/kvserver/main.go

test:
	@echo "Running all tests..."
	@go test ./...

test-race:
	@echo "Running all tests with the race detector..."
	@go test -race -count=1 ./...

test-all:
	@echo "Running record tests..."
	@go test -v ./internal/record
	+@set -e; for stage in $(STAGES); do \
		$(MAKE) test_stage_$$stage; \
	done

record-fixture: export KIND := $(or $(KIND),0)
record-fixture: export KEY := $(KEY)
record-fixture: export VALUE := $(VALUE)
record-fixture:
	@python3 scripts/record_fixture.py

$(STAGE_TARGETS): test_stage_%:
	@echo "Running all tests on Stage $*..."
	@go test -run Stage$* -v ./...
