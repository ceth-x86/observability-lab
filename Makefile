.PHONY: all test test-week01 test-week02 test-week03 lab-week01 lab-week02 lab-week03 bench-week02 help

all: test

## test: Run unit tests across all active modules (weeks 1-3)
test:
	go test -v ./01_telemetry_model_signals/... \
	           ./02_metrics_registry_cardinality/... \
	           ./03_slo_error_budget_burn_rate/...

## test-week01: Run tests for week 01 (telemetry model)
test-week01:
	go test -v ./01_telemetry_model_signals/...

## test-week02: Run tests for week 02 (metric registry)
test-week02:
	go test -v ./02_metrics_registry_cardinality/...

## test-week03: Run tests for week 03 (SLO calculator)
test-week03:
	go test -v ./03_slo_error_budget_burn_rate/...

## lab-week01: Run lab simulation for week 01
lab-week01:
	go run ./01_telemetry_model_signals/lab

## lab-week02: Run cardinality benchmark lab for week 02
lab-week02:
	go run ./02_metrics_registry_cardinality/lab

## lab-week03: Run tail-latency & SLO alerting lab for week 03
lab-week03:
	go run ./03_slo_error_budget_burn_rate/lab

## bench-week02: Run memory and cardinality benchmarks for week 02
bench-week02:
	go test -run '^$$' -bench BenchmarkRegistryCardinality -benchmem ./02_metrics_registry_cardinality/registry

## help: Show available make targets
help:
	@echo "Observability Labs Makefile"
	@echo "Available targets:"
	@grep -E '^## ' $(MAKEFILE_LIST) | sed -e 's/## //g' | awk 'BEGIN {FS = ":"}; {printf "  %-16s %s\n", $$1, $$2}'
