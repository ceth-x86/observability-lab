# Lab 02: Metric Registry and Cardinality

This lab compares a bounded HTTP metric contract with high-cardinality alternatives while request rate remains fixed.

## Metric Contract

`http_requests_total{method,route,status_group}` is a Counter incremented exactly once after each inbound HTTP request completes.
- `method`: Uppercase HTTP method (`GET`, `POST`, `PUT`, `DELETE`).
- `route`: Normalized route template (e.g., `/users/:id`).
- `status_group`: HTTP status class (`1xx`, `2xx`, `3xx`, `4xx`, `5xx`).

Internal outbound retries are not separate inbound requests and must not increment this metric.

The labels `raw_path`, `user_id`, `customer_id`, and `request_id` are **forbidden** because their value domains are unbounded. Record these identifiers in logs or distributed traces; if a metric-to-trace link is required, attach the trace ID as an exemplar.

## Cardinality Budget

Assumptions: 4 methods, 10 routes, 5 status classes, and 20 pods.

- Per pod: `4 * 10 * 5 = 200 series`.
- Fleet total: `200 * 20 = 4,000 series`.
- Budget with a 2x safety margin: `8,000 active series`.

The lab measures series counts per process. Scrape target labels (e.g., `pod` or `instance`) are injected by Prometheus scrapers and multiply total series volume in the storage backend.

## Memory Profiling Metrics

The benchmark distinguishes active registry memory from ephemeral scrape overhead:
- **`RETAINED_HEAP` / `HEAP/SERIES`:** Long-lived Go heap memory occupied by registered series descriptors, atomic values, and label maps after garbage collection (`runtime.GC()`).
- **`SCRAPE_ALLOCS`:** Ephemeral heap memory allocated during exposition rendering (`WriteExposition`).
- **`PAYLOAD`:** Size of the generated Prometheus exposition text format.
- **`TOTAL_ALLOCS`:** Cumulative allocations across the entire scenario lifecycle.

## Running

From the repository root or the week directory:

```bash
go run ./labs/02_metrics_registry_cardinality/lab
go test -run '^$' -bench BenchmarkRegistryCardinality -benchmem ./labs/02_metrics_registry_cardinality/registry
```

Allocation counts depend on the Go runtime version and machine architecture. Focus on relative growth between scenarios rather than treating single numbers as absolute limits.
