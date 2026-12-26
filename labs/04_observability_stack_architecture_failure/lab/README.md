# Lab 04: Architecture Inspector and Observability Stack Failure

## Objective
Model observability as a distributed system with explicit state owners, in-memory buffers, transport protocols, and failure domains. Measure a healthy telemetry baseline and reproduce forensic evidence loss during an observability backend outage.

After completing this lab, you will be able to explain:
- Where each telemetry signal is created, buffered, and persisted.
- Which signals survive component restarts and which are wiped permanently.
- Why a healthy, "green" dashboard after an outage does not guarantee that post-incident evidence was preserved.

---

## Architecture and Deployed Topology

The Docker Compose configuration (`compose.yaml`) starts seven containers in the `observability-lab04` project:

| Component | Role in Lab | Key Architectural Characteristics |
|---|---|---|
| `gateway` | Ingress entrypoint (`GET /work`); calls `orders` and returns response to client. | Edge of the user operation; ingress request rate matches external RPS. |
| `orders` | Intermediate business service; calls `inventory` synchronously. | Downstream dependency failures propagate upstream. |
| `inventory` | Terminal backend service; injects synthetic stock errors when receiving fault headers. | Generates root-cause errors recorded in its span attributes. |
| **Prometheus** | Scrapes `/metrics` endpoints; writes samples to its local TSDB WAL and streams via `remote_write` to VM. | Stateful with persistent disk WAL; survives transient VictoriaMetrics downtime. |
| **VictoriaMetrics** | Single-node TSDB; ingests `remote_write` metrics and serves Grafana PromQL queries. | Long-term persistent metric storage; does not store distributed traces. |
| **OTel Collector** | Receives OTLP traces over HTTP, applies memory limits, batches spans, and outputs to debug logs. | In-memory processing and routing; lacks a durable disk buffer in this configuration. |
| **Grafana** | Queries VictoriaMetrics/Prometheus datasources and renders dashboards. | Visualizer only; dashboard persistence does not preserve metric or trace data. |

```mermaid
flowchart LR
    client["Client / lab.py"] -->|"HTTP /work"| gateway["gateway"]
    gateway -->|"HTTP /work"| orders["orders"]
    orders -->|"HTTP /work"| inventory["inventory"]
    
    prometheus["Prometheus"] -->|"scrape /metrics (5s)"| gateway
    prometheus -->|"scrape /metrics (5s)"| orders
    prometheus -->|"scrape /metrics (5s)"| inventory
    
    gateway -->|"OTLP traces (HTTP)"| collector["OTel Collector"]
    orders -->|"OTLP traces (HTTP)"| collector
    inventory -->|"OTLP traces (HTTP)"| collector
    
    prometheus -->|"scrape internal metrics"| collector
    prometheus -->|"remote_write"| vm["VictoriaMetrics"]
    collector -->|"debug exporter"| logs["Collector stdout / logs"]
    grafana["Grafana"] -->|"PromQL"| vm
    grafana -.->|"PromQL (fallback)"| prometheus
```

---

## State Ownership and Durability Across Restarts

**State ownership** designates which process modifies and manages a given dataset. **Durability** defines whether that data survives process crashes and memory wipes.

| State / Buffer | Physical Location | Persistence & Failure Behavior |
|---|---|---|
| **Application Counters** | Process memory of each Go service | Resets to zero on process restart; un-scraped increments are permanently lost. |
| **SDK Trace Queue** | In-memory ring buffer (up to 2,048 spans) | Volatile; drops unsent spans on crash or export timeout (retries disabled). |
| **Collector Batches** | In-memory batch processor (512 spans/batch) | Volatile; no disk spooling. Process termination drops unexported batches. |
| **Collected Traces** | Host Docker container logs (`json-file`/`local`) | Rotated host logs; contains received spans within log retention, but drops undelivered traces. |
| **Prometheus TSDB & WAL** | Host volume (`prometheus-data`) | Durable within retention (6h / 256MB); WAL preserves samples unsent to VM. |
| **VictoriaMetrics Data** | Host volume (`vm-data`) | Durable on persistent disk; no multi-node replication in single-node mode. |
| **Grafana Configuration** | Host volume (`grafana-data`) and provisioning | Preserves dashboards; does not buffer or retain telemetry metrics. |

> [!IMPORTANT]
> Distinguish between three pipeline stages: **Signal Created**, **Signal Delivered**, and **Signal Persisted**. An application span created successfully in memory does not imply it reached the Collector or durable storage.

---

## Architecture Inspector CLI

[`stack.yaml`](stack.yaml) provides an explicit architectural contract of components, states, queues, and connections. The `architecture-inspector` CLI parses and validates this schema and renders a standalone Mermaid diagram.

```bash
# Validate and render Mermaid diagram from stack definition
go run ./labs/04_observability_stack_architecture_failure/architecture-inspector \
  -input ./labs/04_observability_stack_architecture_failure/lab/stack.yaml
```

### Schema Contract:
- `components`: `id`, `kind`, `version`, `instances >= 1`.
- `states`: `id`, `owner`, `description`, `persistence`, `copies >= 1`, `replication`.
- `queues`: `id`, `owner`, `capacity`, `persistence`, `overflow`.
- `connections`: `from`, `to`, `protocol`, `kind` (`request`, `telemetry`, `query`, `replication`).

---

## Running the Baseline and Failure Scenarios

### Prerequisites
- Docker & Docker Compose
- Go >= 1.24
- Python 3

### 1. Launching the Stack
```bash
cd labs/04_observability_stack_architecture_failure/lab
docker compose up -d --build
```

### 2. Measuring the Healthy Baseline
```bash
python3 lab.py baseline
```
The runner sends 1,200 requests over 60 seconds (20 req/s), waits for final batch exports and scrape intervals, and records telemetry metrics to [`results/baseline.json`](results/baseline.json):
- 1,200 HTTP 200 responses.
- 12 application metric series across the 3 services.
- 6,000 accepted spans in the OTel Collector (5 spans per request).
- 0 export errors.

### 3. Executing the Failure Drill
```bash
python3 lab.py failure
```

The failure drill demonstrates forensic blindness during an infrastructure outage:
1. Verifies healthy baseline telemetry flow.
2. Stops the observability backend (`prometheus`, `victoriametrics`, `otel-collector`, `grafana`).
3. Sends 50 operations with `X-Lab-Fault: inventory`. The inventory service generates a synthetic stock corruption error; the client receives HTTP 503 and a `X-Trace-ID`.
4. Waits for OTel SDK export timeouts (2s timeout, retries disabled). Spans in memory are dropped.
5. Restarts application containers **before** starting the observability backend, simulating an automated deployment or crash loop.
6. Restarts the observability backend and evaluates available forensic data.

### Findings Recorded in [`results/failure.json`](results/failure.json):
- Client received 50 HTTP 503 errors and 50 trace IDs.
- **Collector Spans Found:** 0 (all 50 incident traces dropped during the collector outage).
- **VictoriaMetrics Errors Recorded:** 0 samples for `lab_errors_total` during the outage interval.
- **Application Error Counters:** Reset to 0 upon service restart.
- **Dashboard State:** Returns to all green ("healthy") with 0 recorded errors.

---

## Engineering Takeaways

1. **Observability has its own failure domain:** Co-locating telemetry services on the same host or network without local durable spooling creates shared failure modes.
2. **Push pipelines require durable local ring buffers:** The OTel SDK in-memory buffer without file storage dropped all spans when the collector was unreachable. The trace ID returned to the client is useless without persisted spans.
3. **Pull with WAL protects metric samples:** Prometheus survives downstream TSDB outages by queueing samples in its local disk WAL. However, it cannot recover counter values that were never scraped due to an application crash.
4. **Dashboard green status does not equal incident recovery:** Once restarted, Grafana displays clean, error-free charts. Post-incident analysis is impossible because all evidence vanished during the outage.
