# Observability Systems Engineering Labs

A hands-on engineering laboratory repository for studying systems observability, telemetry data models, high-cardinality time series, and SLO budgeting.

---

## Workspace Navigation

| Module | Topic | Key Engineering Concepts |
|---|---|---|
| [01_telemetry_model_signals](labs/01_telemetry_model_signals/README.md) | Telemetry Signals and Event Context | Strongly-typed attributes, resource identity, signal envelope, event time vs ingest time, trace propagation. |
| [02_metrics_registry_cardinality](labs/02_metrics_registry_cardinality/README.md) | Metric Contracts and Cardinality | Atomic lock-free Counter/Gauge, bounded label schemas, high-cardinality blast radius, Prometheus text exposition. |
| [03_slo_error_budget_burn_rate](labs/03_slo_error_budget_burn_rate/README.md) | SLI, SLO, Error Budgets, and Burn Rates | Multi-window burn-rate alerting, tail latency tradeoffs (Mean vs p99 vs Threshold-Ratio), missing/late sample imputation. |
| [04_observability_stack_architecture_failure](labs/04_observability_stack_architecture_failure/README.md) | Stack Architecture and Failure Modes | Component state ownership, in-memory queueing, architecture inspector CLI, and forensic evidence loss during backend outages. |
| [11_inverted_index_postings_sketches](labs/11_inverted_index_postings_sketches/README.md) | Inverted Index, Postings & Sketches | Inverted index, leapfrog postings intersection, Bloom filters, HyperLogLog, Count-Min Sketch, and regex expansion OOM. |
| [12_timeseries_compression_columnar](labs/12_timeseries_compression_columnar/README.md) | Time-Series Compression & Columnar Encodings | Bitstream I/O, Gorilla DoD & XOR, LEB128/ZigZag, RLE, Dictionary encoding, CRC32C block framing, streaming `Seek`, corruption/fuzz tests, and vendor-benchmark trap drill. |

Interactive HTML lectures on course topics (in Russian) live in [`lectures/`](lectures/README.md).

---

## Module Summaries

### Week 01: Telemetry Model and Signal Correlation
- **Location:** [`labs/01_telemetry_model_signals/`](labs/01_telemetry_model_signals)
- **Problem:** How to correlate metrics, structured logs, and distributed traces without untyped maps or ambiguous identity.
- **Components:**
  - `telemetrymodel`: typed resource model, attributes validation, unified `Envelope[T]` with separate `EventTime` and `IngestTime`.
  - `lab`: simulated synchronous `order-api` to asynchronous `payment-worker` transaction over Kafka with a Stripe timeout failure.

### Week 02: Minimal Metrics Registry & Cardinality
- **Location:** [`labs/02_metrics_registry_cardinality/`](labs/02_metrics_registry_cardinality)
- **Problem:** Why unbounded dimensions (`user_id`, `raw_path`) destroy time-series database (TSDB) performance and how to enforce metric contracts.
- **Components:**
  - `registry`: thread-safe lock-free `Counter` and `Gauge` using atomic CAS loops; strict label validation; streaming Prometheus exposition (`WriteExposition`).
  - `lab`: benchmark comparing bounded route schemas against high-cardinality labels, measuring allocated heap bytes, series count, and scrape payload size.

### Week 03: SLO Calculator & Burn-Rate Alerting
- **Location:** [`labs/03_slo_error_budget_burn_rate/`](labs/03_slo_error_budget_burn_rate)
- **Problem:** Why average latency fails on rare tail events, why p99 alerts falsely on low traffic, and how to handle delayed or missing telemetry.
- **Components:**
  - `slo`: event-based `good/valid` accounting, error budget tracking, burn rate calculation, and time-to-exhaustion (TTE) projections with explicit telemetry quality policies (`exclude`, `drop`, `missing as bad`).
  - `lab`: 60-minute synthetic workload comparing Mean vs p99 vs Threshold-Ratio alerting strategies.
  - `slo-calculator`: CLI tool for evaluating SLO metrics from streaming CSV inputs.

### Week 04: Observability Stack Architecture & Failure Modes
- **Location:** [`labs/04_observability_stack_architecture_failure/`](labs/04_observability_stack_architecture_failure)
- **Problem:** Who owns state across a distributed telemetry stack, what happens when components restart, and why a healthy dashboard after an outage does not mean incident evidence survived.
- **Components:**
  - `architecture`: data model validating component state ownership, in-memory queueing capacities, and connection topologies.
  - `architecture-inspector`: CLI parsing YAML stack topology models and rendering Mermaid sequence and flow diagrams.
  - `lab`: Docker Compose topology (gateway, orders, inventory, Prometheus, VictoriaMetrics, OTel Collector, Grafana) and automated failure drill verifying forensic evidence loss.

### Week 11: Inverted Index, Postings Lists & Probabilistic Sketches
- **Location:** [`labs/11_inverted_index_postings_sketches/`](labs/11_inverted_index_postings_sketches)
- **Problem:** How TSDB engines index millions of time series, why postings intersection order dictates query performance, how probabilistic sketches (Bloom, HLL, Count-Min) track high cardinality in bounded memory, and how near-universal regex expansions trigger catastrophic process OOMs.
- **Components:**
  - `index`: inverted index, multi-way leapfrogging `Intersect` and K-way min-heap `Union`, query execution with selectivity-ordered matcher optimization.
  - `probabilistic`: Kirsch-Mitzenmacher `BloomFilter` ($O(1)$ disk check pruning), `HyperLogLog` ($p=14$, 16 KB, ~0.81% SE) with LinearCounting correction, and `CountMinSketch` for heavy hitter detection.
  - `lab`: 10,000,000 synthetic series dataset with Zipfian skew, comparative order benchmark, exact vs HLL memory analysis, and regex expansion OOM failure drill.
  - `cmd/cardinality-tool`: standalone CLI analyzer computing the TSDB Index Cost Model and reporting heavy hitters.

### Week 12: Time-Series Compression & Columnar Encodings
- **Location:** [`labs/12_timeseries_compression_columnar/`](labs/12_timeseries_compression_columnar)
- **Problem:** How TSDB storage engines compress timestamps, floating-point values, and columnar labels with bounded memory and corruption resilience, how block size trades compression density against `Seek(targetTS)` latency, and why vendor compression benchmarks collapse on noisy production metrics.
- **Components:**
  - `bitstream`: MSB-first `BitWriter`/`BitReader` (1..64 bits) with strict EOF checks and zero panics.
  - `tscompress`: Gorilla Delta-of-Delta timestamps, bit-exact Gorilla XOR `float64`, LEB128 Varint + ZigZag, RLE (`int64`/`string`), Dictionary (+ RLE) encoding, 36-byte CRC32C-framed blocks, zero-allocation streaming iterators + multi-block `SeriesReader.Seek`, plus corruption and `testing.F` fuzz tests.
  - `lab` & `cmd/benchreport`: deterministic 5-dataset benchmark matrix (`smooth_counters`, `noisy_gauges`, `sparse_events`, `constants`, `latency_series`), `128`/`1024`/`8192` seek-granularity trade-off, and `--failure-scenario` reproducing the vendor-benchmark trap.
