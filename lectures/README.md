# Lectures

Interactive HTML explanations for the course lessons. The lectures themselves are in Russian and live in [`html/`](html).

## Contents

### Week 1: Observability and the Signal Map

Best read in order.

- [monitoring-vs-observability.html](html/monitoring-vs-observability.html): known unknowns and unknown unknowns, and why a metric cannot answer a question nobody planned for.
- [signals-and-questions.html](html/signals-and-questions.html): metrics, logs, traces, profiles, and events: which questions each one answers and what it throws away.
- [resource-identity-time.html](html/resource-identity-time.html): resource, instrumentation scope, stream identity, and event time versus observed time.
- [correlation-quality.html](html/correlation-quality.html): how trace context links signals, where the link breaks, and how to judge the quality of telemetry.

### Week 2: Metric Semantics and Cardinality

Best read in order.

- [metric-types.html](html/metric-types.html): Counter, Gauge, Histogram, and Summary, and why quantiles cannot be averaged across pods.
- [monotonicity-temporality.html](html/monotonicity-temporality.html): monotonic sums, cumulative versus delta, lost points, and hidden counter resets.
- [metric-labels.html](html/metric-labels.html): labels as dimensions, target labels versus metric labels, and `honor_labels`.
- [cardinality.html](html/cardinality.html): cardinality as a Cartesian product, series churn, and ways to keep both bounded.
- [exemplars.html](html/exemplars.html): how a histogram bucket links to a single trace and when that link is missing or dead.

### Week 3: SLOs and Alerting

Best read in order.

- [user-centered-sli.html](html/user-centered-sli.html): what counts as a good event and a valid event, and why an outage disappears from the denominator.
- [slo-error-budget.html](html/slo-error-budget.html): availability and latency objectives, the error budget, and the price of each extra nine.
- [burn-rate-alerts.html](html/burn-rate-alerts.html): where the 14.4 threshold comes from and why an alert needs two windows.
- [slo-windows-missing-data.html](html/slo-windows-missing-data.html): measurement windows, missing data, and late data.

### Week 12: Time-Series Compression and Columnar Encodings

Best read in order.

- [integer-timestamp-encoding.html](html/integer-timestamp-encoding.html): first and second differences of timestamps, varint, and zigzag.
- [zigzag-encode-decode.html](html/zigzag-encode-decode.html): how `ZigZagEncode` and `ZigZagDecode` move the sign into the lowest bit using shifts, a mask, and XOR.
- [delta-of-delta-go.html](html/delta-of-delta-go.html): how to read `dod.go`: the encoder and decoder line by line, the `switch` branches, decoder state, and corruption checks.
- [writebit.html](html/writebit.html): how `writeBit()` from Prometheus TSDB appends a single bit to a byte stream.
- [xor-float-encoding.html](html/xor-float-encoding.html): how XOR compresses `float64` values and why decimal fractions get in its way.
- [gorilla-xor-go.html](html/gorilla-xor-go.html): how to read `xor.go`: the encoder and decoder line by line, when the bit window is reused, the shifts that mirror each other, and corruption checks.
- [rle-dictionary-bitpacking.html](html/rle-dictionary-bitpacking.html): dictionaries, runs, and bit packing, and how row order affects them.
- [column-locality-nulls.html](html/column-locality-nulls.html): columnar layout, cache lines, and three ways to store NULL.
- [random-access-vs-streaming.html](html/random-access-vs-streaming.html): why a compressed series is read from the start of a block and how block size is chosen.
- [entropy-codec-selection.html](html/entropy-codec-selection.html): how to predict compression from the properties of the data and choose a codec.

## Viewing a Lecture

GitHub shows HTML files as source code. To see the rendered lecture, open the file from a local clone in a browser, for example `open lectures/html/writebit.html` on macOS. Each file is self-contained: styles and scripts are inlined, so there is no build step.

## Adding a Lecture

Put the file in `html/` and name it after the topic in lowercase Latin letters, with words separated by hyphens. Then add a line to the contents above.
