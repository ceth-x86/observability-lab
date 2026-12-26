# Observability Stack Architecture, State Ownership & Failure Modes

A systems-engineering study, architecture modeling engine, and Docker Compose laboratory investigating how telemetry signals flow through distributed pipelines, who owns state, where memory queues buffer data, and why an observability backend outage destroys post-incident forensic evidence.

---

## Architectural Mechanisms

### 1. State Ownership and Buffer Modeling (`architecture/stack.go`)
An observability system is itself a distributed system with stateful and stateless boundaries, in-memory queues, and independent failure domains:
- **Component Model:** Tracks instances, versions, kinds, and direct query fan-out.
- **State Ownership:** Defines persistence (`disk`, `memory`), copy counts, and replication modes (`synchronous`, `asynchronous`, `none`).
- **Queue Semantics:** Explicitly models capacity, persistence guarantees, and overflow policies (`drop`, `block`).
- **Connection Topologies:** Validates protocols (`HTTP`, `gRPC`, `in-process`) and communication classes (`request`, `telemetry`, `query`, `replication`).

### 2. Architecture Inspector CLI (`architecture-inspector/main.go`)
A deterministic validation and rendering tool that parses stack topology definitions (`stack.yaml`) and generates clean Mermaid sequence and flow diagrams:
```bash
go run ./labs/04_observability_stack_architecture_failure/architecture-inspector -input labs/04_observability_stack_architecture_failure/lab/stack.yaml
```

### 3. Dual-Path Telemetry Pipeline: Scrape vs Push
The lab instruments an end-to-end chain (`gateway` -> `orders` -> `inventory`) with two divergent telemetry paths:
- **Metrics (Pull / Scrape):** Prometheus scrapes `/metrics` endpoints, writes samples into its local TSDB Write-Ahead Log (WAL), and asynchronously streams them via `remote_write` to VictoriaMetrics.
- **Traces (Push / OTLP):** Applications buffer traces in an in-memory OTel SDK batching queue (`max_queue_size=2048`) and push them over HTTP to the OpenTelemetry Collector.

---

## The Outage Experiment: The Illusion of a "Recovered Dashboard"

```mermaid
flowchart LR
    client["Client / lab.py"] -->|"HTTP GET /work"| gateway["gateway<br/>(stateless, port 18080)"]
    gateway -->|"HTTP GET /work"| orders["orders<br/>(stateless, port 18081)"]
    orders -->|"HTTP GET /work"| inventory["inventory<br/>(stateless, port 18082)"]
    
    prometheus["Prometheus TSDB<br/>(WAL + 6h Disk Retention)"] -->|"scrape /metrics"| gateway
    prometheus -->|"scrape /metrics"| orders
    prometheus -->|"scrape /metrics"| inventory
    prometheus -->|"remote_write"| vm["VictoriaMetrics<br/>(single-node TSDB)"]
    
    gateway -->|"OTLP HTTP (memory queue)"| collector["OTel Collector<br/>(batch processor)"]
    orders -->|"OTLP HTTP (memory queue)"| collector
    inventory -->|"OTLP HTTP (memory queue)"| collector
    collector -->|"debug exporter"| logs["Collector stdout / logs"]
    
    grafana["Grafana Dashboard"] -->|"PromQL query"| vm
    grafana -.->|"fallback query"| prometheus

    style prometheus fill:#fff3cd,stroke:#ffc107,color:#856404
    style vm fill:#d4edda,stroke:#28a745,color:#155724
    style collector fill:#f8d7da,stroke:#dc3545,color:#721c24
```

### Component Failure Domains & Durability

| Component | Role in Pipeline | State & Storage | Failure & Restart Behavior |
|---|---|---|---|
| **App Services** (`gateway`, `orders`, `inventory`) | Application processing, OTel SDK tracing, in-memory metric registry | In-memory atomic counters; in-memory span queue | Restart wipes unexported traces and metric baselines. |
| **Prometheus** | Metric scraping and short-term TSDB buffering | Local persistent volume with TSDB WAL | Survives VictoriaMetrics downtime by queueing in WAL. |
| **VictoriaMetrics** | Long-term single-node TSDB | Persistent disk storage (`/storage`) | Recovers upon restart; data during outage relies on Prometheus WAL replay. |
| **OTel Collector** | OTLP ingestion, memory limiter, batching | Ephemeral memory buffer (no local disk WAL) | If downstream or collector restarts, buffered traces are dropped permanently. |
| **Grafana** | Dashboard rendering and PromQL queries | SQLite / persistent settings volume | Visualizer only; green status after restart does not imply incident evidence survived. |

---

## Key Engineering Takeaways

1. **A recovering dashboard masks lost evidence:** Once all containers restart, Grafana displays clean green panels. However, detailed spans containing the root cause (`stock index corruption`) and trace correlation IDs are lost forever if the in-memory Collector crashed during the incident.
2. **Pull with WAL vs Push without WAL:** Prometheus survives intermediate storage outages because its local WAL preserves unsent samples. The OTel Collector without file storage extension operates strictly in memory: when memory limits are reached, telemetry is dropped silently (`lab_export_errors_total` increments).
3. **Bounded Local Durability is Essential:** Critical error evidence requires durable local ring-buffers or structured local event journals rather than pure reliance on network-dependent telemetry push pipelines.

---

## Running Tests and Tools

```bash
# Run week 4 unit tests
make test-week04

# Generate architecture Mermaid diagram
go run ./labs/04_observability_stack_architecture_failure/architecture-inspector \
  -input ./labs/04_observability_stack_architecture_failure/lab/stack.yaml

# Run Docker Compose stack (requires Docker)
cd labs/04_observability_stack_architecture_failure/lab && docker compose up -d
```
