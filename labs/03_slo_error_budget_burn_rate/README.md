# Service Level Objectives (SLO), Error Budgets & Burn-Rate Alerting

A comprehensive Go calculation engine, CLI tool, and simulation laboratory implementing Google SRE workbook patterns for user-centric SLIs, multi-window error budget accounting, burn-rate alerting, and telemetry data-quality handling.

---

## Architectural Mechanisms

### 1. Event-Based Threshold-Ratio SLI (`slo/calculator.go`)
Rather than computing non-aggregatable percentiles (like p99) across distributed instances, the engine models SLIs as binary event ratios:
$$\text{SLI} = \frac{\text{Good Events}}{\text{Valid Events}}$$
- **Valid Events:** Total requests crossing the service boundary that meet input criteria.
- **Good Events:** Valid requests satisfying the user-outcome threshold (e.g. latency $\le 500\text{ ms}$).
- **Overflow-safe math:** Custom helper functions (`checkedAdd`, `checkedMultiply`) guard all 64-bit unsigned integer aggregations against overflow.

### 2. Error Budget & Burn Rate Mechanics
- **Allowed Bad Events:** $\text{Valid} \times (1 - \text{Objective})$.
- **Budget Consumed Fraction:** $\frac{\text{Bad Events}}{\text{Allowed Bad Events}}$.
- **Burn Rate:**
  $$\text{Burn Rate} = \frac{\text{Bad} / \text{Valid}}{1 - \text{Objective}}$$
  A burn rate of $1.0\times$ consumes exactly 100% of the error budget over the designated SLO period (e.g. 30 days). A burn rate of $14.4\times$ depletes the entire budget in 2 days.
- **Time to Exhaustion (TTE):**
  $$\text{TTE} = \frac{\text{Remaining Fraction} \times \text{Window Duration}}{\text{Burn Rate}}$$

### 3. Telemetry Quality Policies: Missing and Late Samples
Real-world telemetry pipelines encounter collection failures, scrape gaps, and network transmission delays:
- `MissingPolicy`:
  - `MissingExclude`: Missing slots do not penalize the SLI, but reduce window `Coverage`.
  - `MissingTreatAsBad`: Pessimistically injects a configured number of valid-but-bad events (`MissingTotal`).
  - `MissingReject`: Hard-fails the calculation if any expected slot is absent (`ErrMissingData`).
- `LatePolicy`:
  - `LateInclude`: Ingests delayed samples regardless of `AllowedLateness`.
  - `LateDrop`: Silently discards late samples.
  - `LateReject`: Fails when sample latency exceeds `AllowedLateness` (`ErrLateSample`).

---

## Alerting Strategies Lab: Tail Latency Tradeoffs

The [`lab/`](lab/) package runs a 60-minute synthetic workload containing a normal phase, a low-traffic window, and an acute tail-latency degradation, comparing alerting strategies under identical traffic volume constraints:

```mermaid
flowchart TD
    Stream["60-Minute Request Stream<br/>(Normal -> Low Traffic -> Degradation)"]
    
    Stream --> Mean["Strategy A: Mean Latency<br/>threshold: > 500ms"]
    Stream --> P99["Strategy B: p99 Percentile<br/>threshold: > 500ms"]
    Stream --> Ratio["Strategy C: Threshold-Ratio SLI<br/>good / valid < 99%"]

    Mean --> MeanResult["Blind to Slow Tails<br/>Fast requests (10ms) hide 1s spikes.<br/>Alert: Never fires."]
    P99 --> P99Result["Raw: Fires on 1s Spike<br/>Gated (min>=100): Suppressed<br/>Tradeoff: Masks low-traffic outages."]
    Ratio --> RatioResult["Raw: Fires on 98% Good<br/>Gated (min>=100): Suppressed<br/>Tradeoff: Masks low-traffic outages."]

    style MeanResult fill:#f8d7da,stroke:#dc3545,color:#721c24
    style P99Result fill:#fff3cd,stroke:#ffc107,color:#856404
    style RatioResult fill:#d4edda,stroke:#28a745,color:#155724
```

### Alert Comparison Matrix (Raw vs Volume-Gated)

| Evaluation Window | Requests | Mean Latency | p99 Latency | Good Ratio | Burn Rate | Raw (p99 / Ratio) | Gated with `minEvents=100` |
|---|---|---|---|---|---|---|---|
| **10:00 - 10:05** (Normal) | 1,000 | 20 ms | 20 ms | 99.50% | 0.50x | ok / ok | ok / ok |
| **10:15 - 10:20** (Low Traffic) | 50 | 35 ms | 1,000 ms | 98.00% | 2.00x | **ALERT / ALERT** | **suppressed (low traffic)** |
| **10:40 - 10:45** (Degradation) | 1,000 | 54 ms | 1,000 ms | 96.00% | 4.00x | **ALERT / ALERT** | **ALERT / ALERT** |

> [!IMPORTANT]
> **The Volume Suppression Tradeoff:** In window 10:15–10:20, 1 slow request out of 50 equates to a 98.00% good ratio (burn rate 2.0x, violating the 99% SLO). Both raw p99 and raw threshold-ratio accurately detect this budget drain. Applying volume gating (`minEvents = 100`) symmetrically silences alerts on tiny samples to prevent alert fatigue, but inevitably introduces a **detection blind spot** for real degradation occurring during low-traffic periods.

### Quality Policy Impact on Budget

| Policy | Good / Valid | Measured SLI | Burn Rate | Budget Left | TTE | Coverage |
|---|---|---|---|---|---|---|
| **`exclude missing, include late`** | 10,949 / 11,040 | 99.176% | 0.824x | 17.57% | 12m 47s | 98.33% |
| **`exclude missing, drop late`** | 10,757 / 10,840 | 99.234% | 0.766x | **23.43% (Masked)** | 18m 22s | 96.67% |
| **`missing as bad, include late`** | 10,949 / 11,050 | 99.086% | 0.914x | **8.60% (Drained)** | 5m 39s | 98.33% |

> [!WARNING]
> Notice how `drop late` creates a dangerous illusion of safety: dropping the delayed bucket with error spikes makes the remaining error budget look **23.43%** instead of the actual **17.57%**.

---

## Running the Module

```bash
# Run all SLO calculator unit tests
make test-week03

# Run the tail-latency comparison lab
make lab-week03

# Evaluate SLO from a CSV file using the standalone CLI
go run ./labs/03_slo_error_budget_burn_rate/slo-calculator -input samples.csv \
  -start 2026-09-08T10:00:00Z -end 2026-09-08T11:00:00Z \
  -step 1m -objective 0.99 -allowed-lateness 90s \
  -missing exclude -late include
```
