# Lab 03: SLO Calculator and Tail-Latency Alerts

This lab follows the course chain:

```text
user outcome -> SLI -> SLO -> error budget -> burn rate -> alert
```

The user outcome is defined as receiving a response within `500 ms`.
- Every request reaching the service boundary is a valid event (`valid event`).
- A request with `latency <= 500 ms` is an acceptable, good event (`good event`).
- The target latency SLO is `99.00%`.

---

## 1. Synthetic Service and Alerting Strategies

The deterministic 60-minute workload models typical production traffic conditions:
1. **Normal operation:** 200 requests/min with a rare slow tail (0.5% requests taking 1 s).
2. **Low-traffic window (10:15–10:20):** only 10 requests/min; exactly 1 slow request occurs across the entire 5-minute window (50 requests total).
3. **True service degradation (10:40–10:45):** 4% of all requests take 1 second (1,000 requests total).
4. **Fast responses:** all other requests take between 10 ms and 20 ms.

The lab evaluates three alerting strategies under identical traffic volume constraints:

| Alert Strategy | Raw Trigger Condition | Engineering Characteristics & Tradeoffs |
|---|---|---|
| **Mean latency** | `mean > 500 ms` | **Completely blind to rare slow tails:** fast requests (10–20 ms) dilute the arithmetic average. Even during acute degradation (10:40), mean latency remains ~54 ms, never alerting. |
| **p99 percentile** | `p99 > 500 ms` | **Tail-sensitive:** detects rare slow events. In the low-traffic window (10:15–10:20), 1 slow request out of 50 pushes p99 to 1 s. Mathematically accurate, but sensitive to small sample sizes. |
| **Threshold-ratio SLI** | `good / valid < 99%` | **Directly maps to the error budget:** 1 slow request out of 50 yields a 98.00% good ratio, consuming error budget at a 2.0x burn rate. Like p99, the raw signal fires on the 1s tail event. |

### The Traffic Volume Suppression Tradeoff

To compare strategies fairly, volume gating (`minEvents = 100`) must be applied symmetrically across all indicators:
- **Raw evaluation (no volume gate):** Both p99 and Threshold-Ratio trigger alerts in the 10:15–10:20 window because 1 failure out of 50 requests represents a 2.0% error rate, exceeding the 1.0% error budget. Labeling this as a p99-only "false alarm" is mathematically unfounded.
- **Gated evaluation (`total < minEvents`):** When traffic is below 100 requests, both p99 and Ratio alerts are suppressed (`suppressed (low traffic)`).
- **The Core Tradeoff:** Volume suppression eliminates on-call alert fatigue caused by single isolated hiccups during quiet hours. However, it introduces an inevitable **detection blind spot**: if a genuine outage strikes during low-traffic hours, alerts are silenced until traffic recovers or errors accumulate.

> [!NOTE]
> While percentiles remain essential for exploring response time distributions, threshold-ratio serves as the standard alerting SLI because events are classified binarily, enabling simple summation of counters across distributed replicas prior to division.

---

## 2. Telemetry Quality: Missing and Late Data

The metric stream deliberately injects telemetry failures:
- Bucket at `10:17` is missing (simulating network partition or scrape failure).
- Bucket at `10:42` (containing an error burst) is delayed by 3 minutes.

The calculator evaluates explicit policies for handling imperfect telemetry:

- **`exclude missing`:** missing intervals are not classified as bad, but reduce overall window coverage (`coverage`).
- **`missing as bad`:** pessimistically imputes a configured number of bad events (`MissingTotal`), accelerating budget drain.
- **`reject`:** fails the calculation if the window contains missing samples.
- **Late data (`late samples`):** can be independently included (`include`), dropped (`drop`), or rejected (`reject`) after `AllowedLateness`.

> [!WARNING]
> Dropping late samples (`drop late`) is particularly dangerous: discarding delayed buckets with errors artificially masks ongoing outages (remaining budget appears as 23.4% instead of the actual 17.6%).

---

## 3. Mathematical Model

```text
SLI                         = good / valid
Allowed bad events          = valid * (1 - SLO)
Budget consumed fraction    = bad / Allowed bad events
Budget remaining fraction   = 1 - Budget consumed fraction
Burn rate                   = (bad / valid) / (1 - SLO)
Time to exhaustion (TTE)    = Budget remaining fraction * Window duration / Burn rate
```

---

## 4. Running the Lab and Tests

From the repository root or the week directory:

```bash
# Run comparison lab
go run ./labs/03_slo_error_budget_burn_rate/lab

# Run all test suites
go test -v ./labs/03_slo_error_budget_burn_rate/...
```
