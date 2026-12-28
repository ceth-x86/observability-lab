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

### Week 4: Monitoring Architecture

Best read in order.

- [checks-state-machines.html](html/checks-state-machines.html): Nagios-style checks, soft and hard states, flapping, and how `for` and `keep_firing_for` decide when to page.
- [aggregation-archives.html](html/aggregation-archives.html): fixed-size archives, rollups that hide spikes, and why percentages cannot be averaged across clusters.
- [pull-versus-push.html](html/pull-versus-push.html): who notices silence, what a receiver outage costs each model, and the Pushgateway traps.
- [metrics-standards-lineage.html](html/metrics-standards-lineage.html): what Prometheus, OpenMetrics, and OpenTelemetry each cover and what is lost in translation.
- [local-global-monitoring.html](html/local-global-monitoring.html): local autonomy versus a global layer, failure domains, and six questions for judging an architecture.

### Week 5: CPU

Best read in order.

- [cpu-scheduler-states.html](html/cpu-scheduler-states.html): running, runnable, and sleeping threads, context switches, and on-CPU versus off-CPU time.
- [cpu-saturation-load.html](html/cpu-saturation-load.html): utilization versus saturation, load average, CPU pressure, and steal time.
- [cpu-throttling.html](html/cpu-throttling.html): how a cgroup quota pauses a container whose average CPU usage is low.
- [kubernetes-cpu-requests-limits.html](html/kubernetes-cpu-requests-limits.html): how requests become weights, limits become quotas, and who gets the CPU under contention.

### Week 6: Memory

Best read in order.

- [virtual-resident-memory.html](html/virtual-resident-memory.html): virtual versus resident memory, anonymous and file-backed pages, minor and major faults.
- [page-cache-working-set.html](html/page-cache-working-set.html): why reads slow down while RSS stays flat, working sets, and refaults.
- [memory-reclaim-psi.html](html/memory-reclaim-psi.html): watermarks, background and direct reclaim, swap, and memory pressure.
- [cgroup-memory-oom.html](html/cgroup-memory-oom.html): what counts toward a container memory limit, how the OOM killer picks a victim, and what evidence remains.

### Week 7: Block I/O, Filesystem, and Network

Best read in order.

- [filesystem-fsync-durability.html](html/filesystem-fsync-durability.html): what `write()` really promises, dirty pages, partial blocks, and the limits of `fsync`.
- [io-queue-depth-littles-law.html](html/io-queue-depth-littles-law.html): IOPS, throughput, latency, and queue depth, and how Little's Law checks that metrics agree.
- [tcp-socket-queues.html](html/tcp-socket-queues.html): `Recv-Q`, `Send-Q`, the receive window, and how a slow reader stops a fast writer.
- [tcp-loss-retransmission.html](html/tcp-loss-retransmission.html): head-of-line blocking, SACK versus the retransmission timer, and why a request retry is a different thing.
- [listen-backlog.html](html/listen-backlog.html): the SYN and accept queues, dropped connections, and what a longer backlog cannot fix.

### Week 8: Rates, Distributions, and Online Statistics

Best read in order.

- [counter-rate-resets.html](html/counter-rate-resets.html): how a rate is derived from a counter, what a restart loses for good, and why `rate` comes before `sum`.
- [scrape-interval-extrapolation.html](html/scrape-interval-extrapolation.html): aliasing, missing samples, and why `increase()` returns fractional events.
- [latency-distributions.html](html/latency-distributions.html): mean, median, percentiles, and variance, and how noisy p99 is on a small sample.
- [heavy-tails-fanout.html](html/heavy-tails-fanout.html): why a rare slow node makes most fan-out requests slow, and what hedging buys.
- [welford-variance.html](html/welford-variance.html): mean and variance of a stream in three numbers, numerical stability, and merging shards.
- [reservoir-sampling-overhead.html](html/reservoir-sampling-overhead.html): a fair random sample from a stream of unknown length, and what measurement itself costs.

### Week 9: WAL and Crash Recovery

Best read in order.

- [wal-framing-torn-writes.html](html/wal-framing-torn-writes.html): record framing, CRC32C, torn writes, and why recovery stops at the first bad record.
- [group-commit-durability.html](html/group-commit-durability.html): what an acknowledgement promises and how one `fsync` serves many writers.
- [checkpoint-idempotent-replay.html](html/checkpoint-idempotent-replay.html): log sequence numbers, a crash during recovery, checkpoint step order, and restart time.

### Week 10: B+ Trees and LSM Trees

Best read in order.

- [btree-pages-splits.html](html/btree-pages-splits.html): pages, fan-out, splits, and the disk cost of small random inserts.
- [lsm-write-read-path.html](html/lsm-write-read-path.html): MemTable, SSTables, the sparse index, and which files a lookup has to open.
- [lsm-compaction-amplification.html](html/lsm-compaction-amplification.html): size-tiered versus leveled compaction, three kinds of amplification, and write stalls.
- [lsm-tombstones-recovery.html](html/lsm-tombstones-recovery.html): why deletes are writes, how deleted keys come back, and what the MANIFEST decides after a crash.

### Week 11: Inverted Indexes and Sketches

Best read in order.

- [inverted-index-postings.html](html/inverted-index-postings.html): postings lists, leapfrog intersection, matcher selectivity, and the cost of regular expressions.
- [postings-bitmaps-sparse-index.html](html/postings-bitmaps-sparse-index.html): sorted lists, deltas, bitmaps, and Roaring, and how a sparse index skips granules.
- [bloom-filter.html](html/bloom-filter.html): why false negatives are impossible, bits per key, and silent overfilling.
- [hyperloglog.html](html/hyperloglog.html): distinct counts from the longest run of zeros, registers, and lossless merging.
- [count-min-sketch.html](html/count-min-sketch.html): frequencies in a small table, one-sided error, and finding heavy hitters.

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
