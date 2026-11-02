# Observability Systems Engineering Labs

A hands-on engineering laboratory repository for studying systems observability, telemetry data models, high-cardinality time series, and SLO budgeting.

---

## Workspace Navigation

| Module | Topic | Key Engineering Concepts |
|---|---|---|
| [01_telemetry_model_signals](01_telemetry_model_signals/README.md) | Telemetry Signals and Event Context | Strongly-typed attributes, resource identity, signal envelope, event time vs ingest time, trace propagation. |
| [02_metrics_registry_cardinality](02_metrics_registry_cardinality/README.md) | Metric Contracts and Cardinality | Atomic lock-free Counter/Gauge, bounded label schemas, high-cardinality blast radius, Prometheus text exposition. |
| [03_slo_error_budget_burn_rate](03_slo_error_budget_burn_rate/README.md) | SLI, SLO, Error Budgets, and Burn Rates | Multi-window burn-rate alerting, tail latency tradeoffs (Mean vs p99 vs Threshold-Ratio), missing/late sample imputation. |

---

## Prerequisites and Quick Start

The repository is configured as a multi-module Go workspace. A top-level [`Makefile`](Makefile) provides standard targets:

```bash
# Run all unit tests across active modules (weeks 1-3)
make test

# Run a specific week's test suite
make test-week01
make test-week02
make test-week03

# Run individual lab simulations
make lab-week01
make lab-week02
make lab-week03

# Run week 02 memory & cardinality benchmark
make bench-week02
```

---

## Module Summaries

### Week 01: Telemetry Model and Signal Correlation
- **Location:** [`01_telemetry_model_signals/`](01_telemetry_model_signals)
- **Problem:** How to correlate metrics, structured logs, and distributed traces without untyped maps or ambiguous identity.
- **Components:**
  - `telemetrymodel`: typed resource model, attributes validation, unified `Envelope[T]` with separate `EventTime` and `IngestTime`.
  - `lab`: simulated synchronous `order-api` to asynchronous `payment-worker` transaction over Kafka with a Stripe timeout failure.
- **Commands:**
  ```bash
  make test-week01
  make lab-week01
  ```

### Week 02: Minimal Metrics Registry & Cardinality
- **Location:** [`02_metrics_registry_cardinality/`](02_metrics_registry_cardinality)
- **Problem:** Why unbounded dimensions (`user_id`, `raw_path`) destroy time-series database (TSDB) performance and how to enforce metric contracts.
- **Components:**
  - `registry`: thread-safe lock-free `Counter` and `Gauge` using atomic CAS loops; strict label validation; streaming Prometheus exposition (`WriteExposition`).
  - `lab`: benchmark comparing bounded route schemas against high-cardinality labels, measuring allocated heap bytes, series count, and scrape payload size.
- **Commands:**
  ```bash
  make test-week02
  make lab-week02
  make bench-week02
  ```

### Week 03: SLO Calculator & Burn-Rate Alerting
- **Location:** [`03_slo_error_budget_burn_rate/`](03_slo_error_budget_burn_rate)
- **Problem:** Why average latency fails on rare tail events, why p99 alerts falsely on low traffic, and how to handle delayed or missing telemetry.
- **Components:**
  - `slo`: event-based `good/valid` accounting, error budget tracking, burn rate calculation, and time-to-exhaustion (TTE) projections with explicit telemetry quality policies (`exclude`, `drop`, `missing as bad`).
  - `lab`: 60-minute synthetic workload comparing Mean vs p99 vs Threshold-Ratio alerting strategies.
  - `slo-calculator`: CLI tool for evaluating SLO metrics from streaming CSV inputs.
- **Commands:**
  ```bash
  make test-week03
  make lab-week03
  ```
