.PHONY: all test test-week01 test-week02 test-week03 test-week04 test-week11 test-week12 lab-week01 lab-week02 lab-week03 lab-week11 lab-week12 failure-week12 diagram-week04 bench-week02 bench-week11 bench-week12 fuzz-week12 cardinality-tool help

all: test

## test: Run unit tests across all active modules (weeks 1-4, 11-12)
test:
	go test -v ./labs/01_telemetry_model_signals/... \
	           ./labs/02_metrics_registry_cardinality/... \
	           ./labs/03_slo_error_budget_burn_rate/... \
	           ./labs/04_observability_stack_architecture_failure/... \
	           ./labs/11_inverted_index_postings_sketches/... \
	           ./labs/12_timeseries_compression_columnar/...

## test-week01: Run tests for week 01 (telemetry model)
test-week01:
	go test -v ./labs/01_telemetry_model_signals/...

## test-week02: Run tests for week 02 (metric registry)
test-week02:
	go test -v ./labs/02_metrics_registry_cardinality/...

## test-week03: Run tests for week 03 (SLO calculator)
test-week03:
	go test -v ./labs/03_slo_error_budget_burn_rate/...

## test-week04: Run tests for week 04 (stack architecture & inspector)
test-week04:
	go test -v ./labs/04_observability_stack_architecture_failure/...

## test-week11: Run tests for week 11 (inverted index, postings & sketches)
test-week11:
	go test -v ./labs/11_inverted_index_postings_sketches/...

## test-week12: Run tests with race detector for week 12 (compression & columnar encodings)
test-week12:
	go test -race -v ./labs/12_timeseries_compression_columnar/...

## lab-week01: Run lab simulation for week 01
lab-week01:
	go run ./labs/01_telemetry_model_signals/lab

## lab-week02: Run cardinality benchmark lab for week 02
lab-week02:
	go run ./labs/02_metrics_registry_cardinality/lab

## lab-week03: Run tail-latency & SLO alerting lab for week 03
lab-week03:
	go run ./labs/03_slo_error_budget_burn_rate/lab

## lab-week11: Run 10M-series index benchmark and failure drill for week 11
lab-week11:
	go run ./labs/11_inverted_index_postings_sketches/lab

## lab-week12: Run 5-dataset compression & seek-granularity benchmark report for week 12
lab-week12:
	go run ./labs/12_timeseries_compression_columnar/cmd/benchreport

## failure-week12: Run vendor-benchmark trap failure scenario for week 12
failure-week12:
	go run ./labs/12_timeseries_compression_columnar/cmd/benchreport --failure-scenario

## diagram-week04: Render Mermaid architecture diagram for week 04
diagram-week04:
	go run ./labs/04_observability_stack_architecture_failure/architecture-inspector \
	       -input ./labs/04_observability_stack_architecture_failure/lab/stack.yaml

## cardinality-tool: Run standalone cardinality & index cost analyzer CLI
cardinality-tool:
	go run ./labs/11_inverted_index_postings_sketches/cmd/cardinality-tool

## bench-week02: Run memory and cardinality benchmarks for week 02
bench-week02:
	go test -run '^$$' -bench BenchmarkRegistryCardinality -benchmem ./labs/02_metrics_registry_cardinality/registry

## bench-week11: Run benchmarks for Bloom filter and HyperLogLog
bench-week11:
	go test -bench . -benchmem ./labs/11_inverted_index_postings_sketches/probabilistic

## bench-week12: Run codec and seek-granularity benchmarks for week 12
bench-week12:
	go test -run '^$$' -bench . -benchmem ./labs/12_timeseries_compression_columnar/...

## fuzz-week12: Run short fuzzing passes for week 12 block and raw codec decoders
fuzz-week12:
	go test -fuzz=FuzzParseAndStreamBlock -fuzztime=5s ./labs/12_timeseries_compression_columnar/tscompress
	go test -fuzz=FuzzDecodeRawCodecs -fuzztime=5s ./labs/12_timeseries_compression_columnar/tscompress

## help: Show available make targets
help:
	@echo "Observability Labs Makefile"
	@echo "Available targets:"
	@grep -E '^## ' $(MAKEFILE_LIST) | sed -e 's/## //g' | awk 'BEGIN {FS = ":"}; {printf "  %-16s %s\n", $$1, $$2}'
