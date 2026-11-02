# Metrics Semantics, Registry, and Cardinality Engineering

A production-grade Go metrics registry and benchmark laboratory evaluating the trade-offs of metric contracts, label schema design, lock-free aggregation, and cardinality blast radius.

---

## Architectural Mechanisms

### 1. Lock-Free Atomic Aggregation (`registry/registry.go`)
Under high concurrency, synchronizing counter increments using `sync.RWMutex` creates significant CPU contention between OS threads.
- `Counter`: Employs `sync/atomic` with CAS loops (`CompareAndSwapUint64` over IEEE 754 float64 bit patterns via `math.Float64bits`).
- `Gauge`: Lock-free `Store` and CAS arithmetic (`Set`, `Inc`, `Dec`, `Add`, `Sub`).
- Invariant guarantees: Rejects negative increments, `NaN`, and `+Inf` deltas (`ErrInvalidCounterDelta`).

### 2. Strict Label Validation and Contract Enforcement
Label names and values define the unique identity of each time series:
- **Canonical sorting:** Label names are sorted alphabetically at metric family registration.
- **Contract verification:** Any call to `.With(labels)` that provides missing or unexpected keys fails fast with `ErrInvalidMetricLabelSet`.
- **Zero-allocation fast path:** Lookup keys (`buildKey`) avoid allocating heap maps on existing series hits, copying labels only when instantiating a new series.

### 3. Streaming Prometheus Text Exposition (`WriteExposition`)
Materializing a full scrape payload as an in-memory string allocates megabytes of transient heap when a process tracks thousands of active series.
- `WriteExposition(w io.Writer)` streams metric lines directly through a `bufio.Writer`.
- Deterministic output: Metric families and series keys are sorted alphabetically.
- Safe escaping: Backslashes, quotes, and newlines in help strings and label values are escaped according to the OpenMetrics/Prometheus specification.

---

## Cardinality Lab: The Blast Radius Experiment

The [`lab/`](lab/) package runs a comparative benchmark across 10,000 requests to measure how label schema choices directly impact active time-series volume, retained heap memory, scrape allocations, and exposition payload size:

| Scenario | Label Schema | Series Count | Retained Heap | Heap / Series | Scrape Allocations | Scrape Payload | Total Allocations | Impact |
|---|---|---|---|---|---|---|---|---|
| **`bounded_route`** | `method`, `route`, `status_group` | **200** | **~0 KB** | 0.0 B | 39.0 KB | **14.9 KB** | 671.4 KB | **Safe bounded contract:** 10,000 requests map into a fixed Cartesian product ($4 \times 10 \times 5 = 200$). |
| **`raw_path`** | `method`, `raw_path`, `status_group` | **10,000** | **1.27 MB** | 133.6 B | 2.31 MB | **896.4 KB** | 7.52 MB | **Catastrophic explosion:** Raw URLs contain entity IDs (`/users/12/orders/120`). 1 request = 1 new time series. |
| **`user_id`** | `method`, `route`, `user_id` | **10,000** | **1.12 MB** | 117.2 B | 2.31 MB | **735.0 KB** | 7.35 MB | **Unbounded tenant domain:** User IDs turn metric series into an inefficient event log. |
| **`customer_and_raw_path`** | `customer_id`, `method`, `raw_path` | **10,000** | **1.33 MB** | 139.4 B | 2.31 MB | **1010.3 KB** | 7.80 MB | **Multiplying dimensions:** Combining two high-cardinality keys produces unconstrained series growth. |

```mermaid
flowchart TD
    Req["10,000 Inbound HTTP Requests"] --> Bounded["Bounded Route Schema<br/>method x route x status"]
    Req --> RawPath["Unbounded Schema<br/>raw_path with entity IDs"]
    
    Bounded --> SafeSeries["Fixed 200 Series<br/>Payload: 15 KB (Constant)"]
    RawPath --> BlownSeries["10,000 Series<br/>Payload: 1 MB per pod<br/>(20 MB across 20 pods per scrape!)"]
    
    style SafeSeries fill:#d4edda,stroke:#28a745,color:#155724
    style BlownSeries fill:#f8d7da,stroke:#dc3545,color:#721c24
```

---

## Cardinality Budgeting Rules

1. **Calculate the Cartesian product before instrumenting:**
   $$\text{Max Series} = \prod_{i=1}^{n} |\text{Domain}(\text{Label}_i)|$$
2. **Account for fleet multipliers:**
   $$\text{Total TSDB Series} = \text{Per-Pod Series} \times \text{Pod Count}$$
   *Example:* 200 series/pod $\times$ 20 pods = 4,000 series. A 2x safety margin sets the operational budget at 8,000 series.
3. **Never attach entity IDs to metrics:**
   Place `user_id`, `order_id`, and raw request URLs in **structured logs** or **trace span attributes**. If metric-to-trace linkage is required, attach the `trace_id` as an **exemplar**.

---

## Running the Module

```bash
# Run all registry unit tests and race detection
make test-week02

# Run the 10,000-request cardinality benchmark lab
make lab-week02

# Run Go memory and CPU benchmarks
make bench-week02
```
