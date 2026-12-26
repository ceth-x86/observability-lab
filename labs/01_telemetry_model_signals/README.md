# Telemetry Model and Unified Signal Generation

A foundational Go package and simulation lab implementing a strongly-typed telemetry model for distributed systems. It models the three primary telemetry pillars (**Metrics, Structured Logs, and Distributed Traces**) wrapped in an immutable signal envelope with unambiguous resource identity and dual timestamping (`EventTime` vs `IngestTime`).

---

## Architecture and Core Invariants

### 1. Strongly Typed Attributes (`attribute.go`)
Untyped key-value maps (`map[string]any`) allow subtle serialization bugs, nil pointer dereferences, and silent type mismatches in high-throughput telemetry pipelines.
- Supported value types: `STRING`, `INT64`, `FLOAT64`, `BOOL`, `STRING_SLICE`.
- Unexported struct fields guarantee that attribute values match their designated type tag.
- Defensive copying on slice inputs prevents concurrent mutation across goroutines.
- Empty or whitespace-only attribute keys are rejected at construction.

### 2. Strict Resource Identity (`resource.go`)
A `Resource` represents the entity emitting telemetry (service instance, pod, container). Ambiguous identity makes correlation across services impossible:
- **Mandatory fields:** `serviceName`, `instanceID`, and `environment` must be non-empty strings.
- Optional scope fields: `namespace`, `version`, and cloud infrastructure attributes (`k8s.node.name`, `region`).
- Constructing a Resource produces a canonical identity string (e.g. `checkout/order-api[api-prod-pod-7f89d]@production (v=v1.4.2)`).

### 3. Unified Signal Envelope (`envelope.go`)
Every signal (metric, log, or span) is wrapped in a generic `Envelope[T]`:
- **Dual Timestamps:**
  - `EventTime`: When the operation actually occurred inside the application process.
  - `IngestTime`: When the telemetry collector (e.g. OpenTelemetry Collector) ingested the signal. Measuring `IngestTime - EventTime` exposes pipeline transport lag.
- Constructor guarantees: An envelope cannot be instantiated with an uninitialized resource, zero `EventTime`, or invalid payload.
- Ingestion order check: `IngestTime` cannot precede `EventTime`.

---

## Lab Simulation: `order-api -> payment-worker`

The [`lab/`](lab/) directory contains an end-to-end execution path demonstrating how a single business transaction simultaneously emits all three signals across two cooperating services.

```mermaid
sequenceDiagram
    autonumber
    actor Client
    participant API as order-api (HTTP Server)
    participant Kafka as Kafka (order-events)
    participant Worker as payment-worker (Consumer)
    participant Stripe as Stripe Payment Gateway

    Client->>API: POST /v1/orders (order_98214)
    activate API
    Note over API: Duration: 25ms
    API->>Kafka: Publish payment job
    API-->>Client: 202 Accepted
    Note over API: Emits: Root Server Span, INFO Log, Duration Metric
    deactivate API

    Note over Kafka: Queue Latency: 5ms
    Kafka->>Worker: Consume payment job
    activate Worker
    Worker->>Stripe: Process charge
    Note over Stripe: 3rd-party Gateway Timeout
    Stripe--XWorker: Timeout
    Note over Worker: Duration: 40ms
    Note over Worker: Emits: Child Consumer Span, ERROR Log, Failure Counter
    deactivate Worker
```

### Signal Distribution by Service Stage

| Stage | Trace Span | Structured Log | Time-Series Metric |
|---|---|---|---|
| **`order-api`** (202 Accepted) | Root server span `POST /v1/orders` (status: `OK`, contains `order.id`, `customer.id`). | `INFO`: "order accepted and enqueued", with `trace_id`, `span_id`, and `duration_ms`. | Histogram point `http.server.duration_ms` = 25ms (`method="POST"`, `route="/v1/orders"`). **No order/customer IDs.** |
| **`payment-worker`** (Failure) | Child consumer span `process_payment_job` (status: `Error`, linked to API span via `parent_span_id`). | `ERROR`: "payment transaction failed", with `error.kind="GatewayTimeout"` and raw error details. | Counter increment `worker.jobs.completed_total` (`job="process_payment_job"`, `status="error"`). |

> [!IMPORTANT]
> Notice the strict cardinality boundary: `order.id` and `customer.id` are attached to spans and structured logs, but **never to metrics**. Injecting high-cardinality identifiers into metrics leads to combinatorial explosion in time-series storage.

---

## Minimal Sufficient Signal Set

Observability engineering requires choosing the lowest-cost, sufficient signal set for any operational question:

| Operational Question | Minimal Sufficient Signal Set | Rationale |
|---|---|---|
| **What is the global error rate and p99 latency across all services?** | **Metrics** | Pre-aggregated numeric counters and histogram buckets provide $O(1)$ query complexity without scanning raw events. |
| **Why did order `#98214` fail?** | **Trace + Logs** | The trace isolates which service failed (`payment-worker`), and the error log provides the exact exception (`stripe gateway did not respond within 30000ms`). |
| **Which downstream call caused the latency spike in trace `4bf92f...`?** | **Trace** | Spans explicitly map parent-child network boundaries and timings across distributed services. |
| **What was the exact validation error returned to customer `cust_404`?** | **Structured Log** | Unbounded string payloads and user-specific errors belong in logs, not in metric labels or trace names. |

---

## Running the Lab and Tests

```bash
# Run unit tests verifying constructor invariants and immutability
go test -v ./labs/01_telemetry_model_signals/...

# Execute end-to-end signal emission simulation
go run ./labs/01_telemetry_model_signals/lab
```
