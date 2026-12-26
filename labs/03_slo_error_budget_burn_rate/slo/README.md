# Event-Based SLO Calculator

Package `slo` calculates an event-based Service Level Indicator and its derived SLO values from bucketed `good/total` samples. It also makes missing and late telemetry explicit instead of silently treating incomplete data as healthy.

The package implements this chain:

```text
user outcome
    -> good and valid event counts
    -> SLI
    -> SLO objective
    -> error budget
    -> burn rate
    -> time to exhaustion
```

It is intentionally independent of Prometheus, OpenTelemetry, or a particular service. A caller first converts its telemetry into `Sample` values and then evaluates a selected time window with `Calculate`.

## Core terminology

An event-based SLI divides events into two sets:

- **valid events** are all attempts that belong in the measurement;
- **good events** are valid events that satisfy the user-facing success criterion;
- **bad events** are valid events that do not satisfy the criterion.

In the Go API, `Sample.Total` means **valid events**. It must not be confused with “events that happened to produce telemetry.” For example, if user-visible timeouts belong in an availability SLI, they must be represented in `Total` even if normal request-completion instrumentation cannot observe them.

For a latency SLI with a `500 ms` threshold:

```text
Good  = requests with latency <= 500 ms
Total = all user requests in scope
Bad   = Total - Good
```

## Quick start

```go
package main

import (
    "fmt"
    "log"
    "time"

    "telemetrymodel/week-03/slo"
)

func main() {
    start := time.Date(2026, time.September, 8, 10, 0, 0, 0, time.UTC)
    samples := []slo.Sample{
        {
            Timestamp:  start,
            ReceivedAt: start.Add(10 * time.Second),
            Good:       99,
            Total:      100,
        },
        {
            Timestamp:  start.Add(time.Minute),
            ReceivedAt: start.Add(time.Minute + 10*time.Second),
            Good:       100,
            Total:      100,
        },
    }

    result, err := slo.Calculate(slo.Config{
        Objective:       0.99,
        Step:            time.Minute,
        AllowedLateness: 30 * time.Second,
        MissingPolicy:   slo.MissingExclude,
        LatePolicy:      slo.LateInclude,
    }, start, start.Add(2*time.Minute), samples)
    if err != nil {
        log.Fatal(err)
    }

    fmt.Printf("SLI: %.2f%%\n", result.GoodRatio*100)
    fmt.Printf("budget remaining: %.2f%%\n", result.ErrorBudgetRemainingFraction*100)
    fmt.Printf("burn rate: %.2fx\n", result.BurnRate)
    fmt.Printf("time to exhaustion: %s\n", result.TimeToExhaustion)
}
```

The example contains `199/200` good events:

```text
SLI                       = 99.5%
allowed bad events        = 2
consumed bad events       = 1
budget remaining          = 50%
burn rate                 = 0.5x
time to exhaustion        = 2m
coverage                  = 100%
```

## Input model

### `Config`

`Config` defines the SLO target, sample cadence, and telemetry-quality decisions.

| Field | Meaning |
|---|---|
| `Objective` | Required good-event ratio. `0.99` means a `99%` SLO. It must be strictly between `0` and `1`. |
| `Step` | Width of one expected sample slot. A one-hour window with `Step=1m` contains 60 slots. |
| `AllowedLateness` | Maximum permitted `ReceivedAt-Timestamp` delay before a sample is classified as late. |
| `MissingPolicy` | Determines what happens when an expected slot has no accepted sample. |
| `LatePolicy` | Determines whether a late sample is included, dropped, or rejected. |
| `MissingTotal` | Number of valid-but-bad events added for each missing slot under `MissingTreatAsBad`. |

`MissingTotal` must be positive when `MissingPolicy` is `MissingTreatAsBad`. It is ignored by the other missing-data policies.

### `Sample`

Each `Sample` contains **Delta counts for one point in event time**.

| Field | Meaning |
|---|---|
| `Timestamp` | Event time used to place the sample into a `Step`-sized slot. |
| `ReceivedAt` | Ingest time used to measure delivery delay. The zero value means arrival at `Timestamp`. |
| `Good` | Number of valid events satisfying the SLI criterion. |
| `Total` | Number of valid events. It must be greater than or equal to `Good`. |

Do not pass raw cumulative counter values directly. Given cumulative values `100 -> 170 -> 220`, the calculator expects interval deltas such as `70` and `50`, with counter resets handled before constructing the samples. Adding cumulative values would count the same events repeatedly.

Multiple samples may fall into the same time slot. Their `Good` and `Total` values are all aggregated, while the slot contributes only once to `PresentSamples`.

### `Result`

`Result` contains both SLO values and measurement-pipeline diagnostics.

| Group | Fields | Meaning |
|---|---|---|
| Window | `WindowStart`, `WindowEnd` | Evaluated half-open interval `[start, end)`. |
| Event counts | `Good`, `Bad`, `Total` | Counts used by the final SLI after all policies are applied. |
| SLI | `GoodRatio` | `Good/Total`. |
| Budget | `ErrorBudgetAllowed`, `ErrorBudgetConsumed`, `ErrorBudgetConsumedFraction` | Allowed bad events and the amount charged to the budget. |
| Remaining budget | `ErrorBudgetRemaining`, `ErrorBudgetRemainingFraction` | Signed remaining balance. Negative values mean the budget is exhausted. |
| Burn | `BurnRate` | Actual bad-event ratio divided by the allowed bad-event ratio. |
| Forecast | `TimeToExhaustion`, `TimeToExhaustionKnown` | Estimated time until the remaining budget reaches zero at the measured burn rate. |
| Coverage | `ExpectedSamples`, `PresentSamples`, `MissingSamples`, `Coverage` | Completeness of the requested sample window. |
| Lateness | `LateSamples`, `DroppedLateSamples` | Late data observed and removed. |
| Imputation | `ImputedTotal` | Valid-but-bad events added by `MissingTreatAsBad`. |

`Coverage` is calculated before missing-data imputation. Adding synthetic bad events does not pretend that telemetry was actually present.

The package does not store a separate pass/fail field. A caller can evaluate the objective with `result.GoodRatio >= config.Objective`.

## Window and slot semantics

`Calculate` evaluates a half-open window:

```text
[start, end)
```

A sample at `start` is included. A sample exactly at `end` belongs to the next window and is ignored. Samples outside the requested window do not affect the calculation.

The window length must be divisible by `Step`:

```text
expected samples = (end - start) / Step
```

For example:

```text
start = 10:00
end   = 10:05
Step  = 1m

expected slots:
10:00, 10:01, 10:02, 10:03, 10:04
```

Samples are assigned to slots by their offset from `start`:

```text
slot = (Timestamp - start) / Step
```

This is integer duration division. A timestamp does not have to lie exactly on a slot boundary; for example, with `Step=1m`, timestamps `10:02:05` and `10:02:40` both occupy the `10:02` slot.

## Calculation pipeline

The package processes a window in a fixed order:

```text
validate configuration
    -> select samples in [start, end)
    -> validate good/total and event/ingest time
    -> classify and handle late samples
    -> aggregate accepted good/total counts
    -> count present and missing slots
    -> apply the missing-data policy
    -> calculate SLI, error budget, burn rate, and TTE
```

The order matters. In particular, a sample removed by `LateDrop` no longer fills its time slot. If no other accepted sample occupies that slot, the slot becomes missing and the selected `MissingPolicy` is applied to it.

## SLO formulas

Let:

```text
G = good events
N = valid events
B = bad events = N - G
O = SLO objective
T = evaluated SLO window duration
```

The calculator uses:

```text
SLI                            = G / N
error budget ratio             = 1 - O
allowed bad events             = N * (1 - O)
budget consumed fraction       = B / allowed bad events
budget remaining               = allowed bad events - B
budget remaining fraction      = budget remaining / allowed bad events
burn rate                      = (B / N) / (1 - O)
time to exhaustion             = remaining fraction * T / burn rate
```

### Reading burn rate

| Burn rate | Interpretation |
|---:|---|
| `0x` | No bad events were observed. |
| `<1x` | Budget is being consumed slower than the SLO permits. |
| `1x` | A full budget would be consumed over one SLO window at this rate. |
| `>1x` | Budget is being consumed faster than permitted. |

### Reading time to exhaustion

`TimeToExhaustion` is a projection, not a guarantee. It assumes that the measured burn rate continues unchanged.

- If the budget is already exhausted, `TimeToExhaustionKnown` is `true` and the duration is zero.
- If no bad events were observed, burn rate is zero, `TimeToExhaustionKnown` is `false`, and exhaustion is treated as non-finite.
- Otherwise, `TimeToExhaustionKnown` is `true` and the duration contains the estimate.

The duration `end-start` is treated as the SLO window `T`. If a caller evaluates only a short alert window, its TTE is therefore relative to that short window, not automatically to a separate 30-day reporting period.

## Missing-data policies

Missing telemetry is not inherently good or bad. A missing slot can mean no traffic, a broken exporter, Collector overload, a failed scrape, backend loss, or an instrumentation bug. The caller must choose a policy deliberately.

| Policy | Behavior | Main tradeoff |
|---|---|---|
| `MissingExclude` | Leaves the absent slot out of `Good` and `Total`; reports lower coverage. | Avoids inventing events, but can make the SLI optimistic if bad events were lost. |
| `MissingTreatAsBad` | Adds `MissingTotal` to `Total` for every missing slot and adds nothing to `Good`. | Fails pessimistically, but depends on a traffic estimate that may be wrong. |
| `MissingReject` | Returns `ErrMissingData` if any expected slot is absent. | Prevents decisions based on incomplete windows, but produces no SLO result until data is complete. |

When traffic varies significantly, a single fixed `MissingTotal` may be a poor estimate. A production system should use supporting signals such as request volume, `up`, exporter errors, and last-successful-sample age before deciding how a gap should affect an SLO.

## Late-data policies

A sample is late when:

```text
ReceivedAt - Timestamp > AllowedLateness
```

A delay exactly equal to `AllowedLateness` is accepted as on time.

| Policy | Behavior | Main tradeoff |
|---|---|---|
| `LateInclude` | Counts the sample and records it in `LateSamples`. | Produces a more complete retrospective result, but historical values may change as data arrives. |
| `LateDrop` | Removes the sample, increments `DroppedLateSamples`, and may create a missing slot. | Enforces a fixed lateness boundary, but can bias the SLI when late data is not representative. |
| `LateReject` | Returns `ErrLateSample` at the first late sample. | Makes lateness impossible to ignore, but prevents calculation until input is corrected or the policy changes. |

Late bad events are especially dangerous: dropping them removes events from both `Bad` and `Total`, potentially making the service look healthier than it was.

## No traffic versus missing telemetry

These cases are different:

```text
Sample{Good: 0, Total: 0}  -> telemetry is present, but no valid events occurred
no Sample for a slot       -> telemetry coverage is missing
```

Slots containing a zero-total sample count as present for coverage. If the final aggregated `Total` is still zero, `Calculate` returns `ErrNoData` because `Good/Total` is undefined. The returned partial `Result` still contains window and coverage diagnostics.

## Errors and validation

The package exposes sentinel errors so callers can use `errors.Is`:

```go
result, err := slo.Calculate(config, start, end, samples)
switch {
case errors.Is(err, slo.ErrNoData):
    // No valid events exist, but result still contains coverage diagnostics.
case errors.Is(err, slo.ErrMissingData):
    // MissingReject rejected an incomplete window.
case errors.Is(err, slo.ErrLateSample):
    // LateReject found data beyond the allowed lateness.
case err != nil:
    // Invalid configuration, invalid sample, or numeric overflow.
}
```

| Error | Typical causes |
|---|---|
| `ErrInvalidConfig` | Invalid objective, non-positive step, negative lateness, invalid policy, misaligned window, or missing imputation size. |
| `ErrInvalidSample` | `Good > Total`, ingest time before event time, or count overflow. |
| `ErrMissingData` | At least one expected slot is missing under `MissingReject`. |
| `ErrLateSample` | A sample exceeds allowed lateness under `LateReject`. |
| `ErrNoData` | No valid events remain after filtering and policy application. |

The implementation uses checked `uint64` addition and multiplication. Counter overflow is reported rather than silently wrapping around and producing a plausible but incorrect SLI.

## Prometheus histogram mapping

A threshold latency SLI can be constructed from an aggregatable Prometheus Histogram:

```promql
sum(rate(http_request_duration_seconds_bucket{le="0.5"}[5m]))
/
sum(rate(http_request_duration_seconds_count[5m]))
```

Conceptually:

```text
Sample.Good  <- increase of the le="0.5" bucket during Step
Sample.Total <- increase of _count during Step
```

The conversion layer must handle cumulative counter resets and produce non-overlapping Delta counts before calling this package.

## Current scope and limitations

- The package calculates event-based `good/total` SLIs; it does not calculate percentiles or means.
- Inputs are already bucketed Delta counts; the package does not query a metrics backend.
- It does not infer why data is missing or select a policy automatically.
- Budget state and burn rate are calculated from the same input window.
- It does not implement multi-window burn-rate alerting such as `1h/5m` or `6h/30m` pairs.
- It does not persist rolling-window state; callers provide the complete window on every calculation.
- `ErrorBudgetAllowed` is fractional because `N*(1-O)` need not be an integer. The package does not round it to a whole request.

These boundaries keep the calculator deterministic and make policy assumptions visible to the caller.

## Related executables

- [CSV calculator](../slo-calculator) reads `timestamp,received_at,good,total` samples and prints a human-readable result.
- [Lab 03](../lab) generates a rare slow tail, compares mean/p99/threshold-ratio alerts, and demonstrates missing and late samples.

## Tests

Run the package tests with:

```bash
go test ./week-03/slo
```

The tests cover:

- exclusion and pessimistic imputation of missing samples;
- include, drop, and reject policies for late samples;
- missing-data rejection;
- zero-bad-event TTE behavior;
- invalid objectives, misaligned windows, invalid counts, and empty data.
