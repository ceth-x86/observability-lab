# Time-Series Compression & Columnar Encodings

A pure Go standard-library implementation of time-series and columnar compression codecs, framed binary blocks with Castagnoli CRC32C integrity checks, zero-allocation streaming iterators with timestamp `Seek`, corruption & fuzz tests, a 5-dataset benchmark laboratory, and a vendor-benchmark failure drill.

---

## Architecture & Components

### 1. Bit-Level I/O (`bitstream/`)
- `BitWriter` and `BitReader` supporting MSB-first packing/unpacking of `1..64` bits per operation.
- Strict bounds checks on every read (returns `io.ErrUnexpectedEOF`, never panics) and bit-count validation (`ErrInvalidBitCount` outside `[1, 64]`).
- `CheckZeroPadding()` detects non-zero trailing padding bits or unconsumed trailing bytes after decoding a block.

### 2. Time-Series & Columnar Codecs (`tscompress/`)
- **Gorilla Delta-of-Delta Timestamps (`dod.go`)**:
  - Stores `t[0]` (64 bits), first delta `d1 = t[1] - t[0]` (64 bits), then prefix-encodes second-order differences `dod = d[i] - d[i-1]`:
    - `0` (1 bit): `dod == 0`
    - `10` + 14 bits: `dod ∈ [-8191, 8192]`
    - `110` + 17 bits: `dod ∈ [-65535, 65536]`
    - `1110` + 20 bits: `dod ∈ [-524287, 524288]`
    - `1111` + 64 bits: arbitrary fallback
  - These are the ranges Prometheus uses. The Gorilla paper has 7/9/12 bits because its timestamps are in seconds; here they are in milliseconds, so the same drift is 1000 times larger. The trade-off: even ±10 ms of jitter now costs 16 bits instead of 9.
  - Uses modular 64-bit arithmetic (`uint64` wraparound) so negative deltas and `math.MinInt64`/`math.MaxInt64` transitions round-trip losslessly.
- **Gorilla XOR Float64 Values (`xor.go`)**:
  - Operates directly on IEEE-754 bit patterns (`math.Float64bits`), preserving `-0.0`, `+0.0`, quiet/signaling `NaN` payloads, `±Inf`, and subnormals bit-for-bit.
  - Prefix `0` (1 bit) for unchanged values, `10` + meaningful bits when fitting inside the previous `(leading, trailing)` window, and `11` + 5-bit `leading` (0..31) + 6-bit `(sigBits - 1)` (representing 1..64 cleanly) + meaningful bits for new windows.
- **Varint + ZigZag (`varint.go`)**:
  - Unsigned LEB128 (`uint64`) with strict 10-byte / 64-bit overflow detection (`ErrVarintOverflow`).
  - ZigZag bijection for signed `int64`, plus first-order `Delta + ZigZag + Varint` (`CodecDeltaZigZagInt64`).
- **Run-Length Encoding (`rle.go`)**:
  - `(value, run_length)` encoding for `int64` (`CodecRLEInt64`) and `string` (`CodecRLEString`) columns, rejecting zero run lengths and run-sum overflows before slice allocation.
- **Dictionary Encoding (`dict.go`)**:
  - Unique string table followed by either dense varint codes (`CodecDictString`) or RLE-compressed codes (`CodecDictRLEString`).

### 3. Unified Block Framing & Integrity (`block.go`)

Every encoded column or paired time-series chunk is framed with a fixed 36-byte little-endian header:

```text
Offset  Size  Field        Description
------  ----  -----------  ------------------------------------------------------
0       4     Magic        ASCII "TSCB"
4       1     Version      Format version (2; v1 had 7/9/12-bit DoD buckets)
5       1     CodecID      1=DoD, 2=XOR, 3=VarintU64, 4=VarintI64, 5=DeltaI64,
                           6=RLEI64, 7=RLEStr, 8=DictStr, 9=DictRLEStr, 10=Pair
6       2     Flags        Reserved (must be 0 in v2)
8       4     Count        Number of encoded samples in block (uint32)
12      8     MinTS        Minimum timestamp in block (int64)
20      8     MaxTS        Maximum timestamp in block (int64)
28      4     PayloadLen   Compressed payload length in bytes (uint32)
32      4     CRC32C       Castagnoli CRC32C over header[0:32] || payload
36      N     Payload      Codec-specific compressed bytes
```

For `CodecPairTSValue` (ID 10), the payload stores `[4-byte tsPayloadLen LE][DoD tsPayload][Gorilla XOR valPayload]`, amortizing one 36-byte header across both timestamps and values.

### 4. Streaming Decoders & `Seek(targetTS)` (`stream.go`)
- Streaming iterators (`TimestampIterator`, `FloatIterator`, `SampleIterator`, `Uint64Iterator`, `Int64Iterator`, `StringIterator`) expose `Next() bool`, `Value() T`, `Err() error` without materializing the full column slice (`160 B/op`, `1 alloc/op` for 10,000 samples).
- `SeriesReader` wraps multi-block paired series: `Seek(targetTS)` binary-searches block headers (`MaxTS >= targetTS`) in $O(\log(N/B))$ and scans only inside the target block (`0 B/op`, `0 allocs/op` per seek).
- **`Seek` assumes sorted timestamps.** It returns the first point in storage order with `TS >= targetTS`. On out-of-order data this can silently be a different point even when `targetTS` is stored: for timestamps `100, 200, 150`, `Seek(150)` stops at `200`. Sort points before encoding if exact lookups matter.

---

## Commands

Run from `labs/12_timeseries_compression_columnar/` (or via root `Makefile` targets):

```bash
# Unit tests, edge cases, and corruption tests with race detector
go test -race -v ./...

# Fuzz decoders (framed blocks + raw codecs bypassing CRC)
go test -fuzz=FuzzParseAndStreamBlock -fuzztime=10s ./tscompress
go test -fuzz=FuzzDecodeRawCodecs -fuzztime=10s ./tscompress

# Standard Go microbenchmarks with allocations
go test -run '^$' -bench=. -benchmem ./...

# Full 5-dataset compression & seek-granularity report (100k points/series)
go run ./cmd/benchreport

# Reproduce the vendor-benchmark failure scenario
go run ./cmd/benchreport --failure-scenario
```

Root workspace `Makefile` shortcuts:
```bash
make test-week12
make lab-week12
make failure-week12
make bench-week12
make fuzz-week12
```

---

## Real Benchmark Results

Measured on Linux `amd64` (Intel Xeon @ 2.10GHz, 4 vCPU, Go 1.27.5, `N = 100,000` points per series, `block_size = 1024`, all sizes include 36-byte headers + CRC32C):

### 1. Compression Matrix (`go run ./cmd/benchreport`)

```text
DATASET            CODEC             LOG B/S  CMP b/s   RATIO ENC ns/s ENC smp/s ENC KB/op DEC ns/s DEC smp/s  DEC B/op D_ALLOC
-------------------------------------------------------------------------------------------------------------------------------
smooth_counters    pair-dod-xor        16.00    31.72   4.03x     26.9     37.2M    1626.4     31.7     31.6M      6880       2
smooth_counters    gorilla-dod-ts       8.00    16.01   4.00x     13.4     74.8M     689.2     25.4     39.4M     15680      98
smooth_counters    gorilla-xor-f64      8.00    15.96   4.01x     23.5     42.6M     528.5     14.5     69.1M     15680      98
smooth_counters    delta-zigzag-i64     8.00     8.30   7.71x      2.0    500.1M     307.9      7.0    143.5M     21952      98
noisy_gauges       pair-dod-xor        16.00    72.36   1.77x     53.0     18.9M    5259.7     43.2     23.1M      6881       2
noisy_gauges       gorilla-dod-ts       8.00    16.01   4.00x     11.8     84.8M     688.9     10.4     96.2M     15680      98
noisy_gauges       gorilla-xor-f64      8.00    56.59   1.13x     45.5     22.0M    3757.5     22.8     43.9M     15680      98
sparse_events      pair-dod-xor        16.00    46.67   2.74x     35.6     28.1M    3720.7     35.0     28.6M      6880       2
sparse_events      gorilla-dod-ts       8.00    44.40   1.44x     36.0     27.8M    2914.7     25.9     38.6M     15680      98
sparse_events      gorilla-xor-f64      8.00     2.52  25.35x      3.6    278.7M     254.8      5.7    176.1M     15680      98
sparse_events      varint-zigzag-i64    8.00     8.28   7.73x      2.0    492.8M     307.9      4.0    249.6M     21952      98
sparse_events      rle-i64              8.00     1.44  44.33x      1.8    552.0M     118.7      2.9    346.6M     21952      98
constants          pair-dod-xor        16.00     2.50  51.16x      6.3    158.3M     390.1     11.9     84.0M      6880       2
constants          gorilla-dod-ts       8.00     1.41  45.46x      3.2    309.4M     130.8      9.3    108.0M     15680      98
constants          gorilla-xor-f64      8.00     1.34  47.59x      3.2    315.4M     239.0      4.8    210.0M     15680      98
constants          rle-i64              8.00     0.31 209.31x      0.8   1213.3M     104.9      2.6    391.7M     21952      98
constants(labels)  rle-string          58.64     1.24 379.28x      3.6    277.8M     409.0      2.2    449.7M     28096     292
constants(labels)  dict-string         58.64     9.20  51.01x     16.7     59.9M    1249.4      6.1    162.6M     30880     386
constants(labels)  dict-rle-string     58.64     1.24 378.16x     16.2     61.6M     999.2      4.9    202.1M     30880     386
latency_series     pair-dod-xor        16.00    73.99   1.73x     65.9     15.2M    5275.9     43.1     23.2M      6880       2
latency_series     gorilla-dod-ts       8.00    16.20   3.95x     14.8     67.8M     698.7     13.1     76.5M     15680      98
latency_series     gorilla-xor-f64      8.00    58.04   1.10x     36.6     27.3M    3757.5     22.7     44.1M     15680      98
latency_series     delta-zigzag-i64     8.00    21.29   3.01x      8.3    120.0M     782.5     10.3     97.0M     21952      98
latency_series     gorilla-xor-us       8.00    25.46   2.51x     23.5     42.6M    1195.5     25.8     38.7M     15680      98
latency_series     varint-zigzag-i64    8.00    24.01   2.67x      4.4    228.2M     791.4      6.1    164.9M     21952      98
```

> **Comparing codecs on `latency_series`:** the integer codecs get latencies rounded to whole microseconds, while `gorilla-xor-f64` keeps every bit of the original `float64`. Comparing `2.67x` or `3.01x` with `1.10x` therefore mostly measures the rounding. `gorilla-xor-us` runs XOR on the same rounded values: `25.46` bits per sample against `24.01` for varint and `21.29` for delta, so the codecs themselves are close.

### 2. Seek Granularity Trade-Off (`128` vs `1024` vs `8192`)

```text
BLOCK_SZ     BLOCKS TOTAL_BYTES  HDR_OVHD%  b/sample   RATIO AVG_SEEK_NS  AVG_DECODED  ALLOCS/SK
------------------------------------------------------------------------------------------------
128             782      413871      6.80%     33.11   3.87x        2227         64.3          0
1024             98      396536      0.89%     31.72   4.03x       17302        509.0          0
8192             13      440695      0.11%     35.26   3.63x      111434       4013.7          0
```

> **Key engineering insight:** Moving from `128` to `1024` drops block header overhead from `6.80%` to `0.89%` and improves density (`33.11` → `31.72 b/sample`), at the cost of `~8x` slower seeks (`64` → `509` decoded points). Pushing further to `8192` makes seeks another `~6x` slower (`4,014` decoded points) and also *hurts* density (`35.26 b/sample`).
>
> The density loss comes from the XOR window. The encoder keeps the current `(leading, trailing)` window for as long as the next XOR fits inside it, even if a much narrower one would do. A wide window, left behind by a counter reset for example, can therefore stay for thousands of samples. It is not stuck until the end of the block: an XOR that does not fit replaces the window, and at `8192` about a third of the replacements are narrower than the window before. But a new block always starts without a window, so small blocks get rid of a bad one sooner.

### 3. Failure Scenario: The Vendor Benchmark Trap (`go run ./cmd/benchreport --failure-scenario`)

```text
SCENARIO                              B/sample b/sample   TS_b/s  VAL_b/s   RATIO  VS_DEMO   XOR_0% XOR>=48b DoD_64b%
---------------------------------------------------------------------------------------------------------------------
1. Vendor Demo (smooth, 0ms jitter)       1.23     9.86     1.12     8.42  12.98x    1.00x    33.2%     0.0%     0.0%
2. Prod Noisy Gauge (noise, ±10ms)        9.03    72.28    15.72    56.23   1.77x    7.33x     0.0%    99.9%     0.0%
3. Noisy + irregular 5-45s intervals      9.40    75.17    18.62    56.23   1.70x    7.62x     0.0%    99.9%     0.0%
4. Noisy + 5% out-of-order                7.59    60.69     4.14    56.23   2.11x    6.16x     0.0%    99.9%     0.0%
5. Noisy + irregular + out-of-order       9.46    75.70    19.15    56.23   1.69x    7.68x     0.0%    99.9%     0.0%
```

- **Mantissa noise** defeats Gorilla XOR: `99.9%` of values need wide (`≥48-bit`) payloads, and a value grows from `8.42` to `56.23` bits. This is the main cost in every noisy scenario.
- **Timestamp jitter of ±10 ms** adds the rest of scenario 2: a timestamp goes from `1.12` to `15.72` bits. Jitter that small already needs the narrowest non-zero bucket.
- **Irregular intervals** (5–45 s) cost `18.62` bits per timestamp on their own, not much more than ±10 ms of jitter.
- **Out-of-order points** (5%) cost `4.14` bits on an otherwise regular grid, and only `0.53` on top of irregular intervals. When both occur, almost all of the timestamp cost comes from the intervals.
- **Bucket ranges matter as much as the data.** With the paper's 7/9/12-bit buckets on millisecond timestamps, scenario 5 took `15.01 B/sample`, because `91.3%` of the timestamps fell into the 68-bit fallback. With 14/17/20 bits none do, and it takes `9.46 B/sample`.

### 4. Standard Go Benchmarks (`go test -run '^$' -bench=. -benchmem ./...`)

```text
BenchmarkDoDTimestamps/Encode-4                                  148089 ns/op  540.22 MB/s  87296 B/op  5 allocs/op
BenchmarkDoDTimestamps/StreamDecode-4                            203260 ns/op  393.58 MB/s  160 B/op  1 allocs/op
BenchmarkGorillaXOR/smooth_counters/Encode-4                     121477 ns/op  658.56 MB/s  40960 B/op  2 allocs/op
BenchmarkGorillaXOR/smooth_counters/StreamDecode-4               119884 ns/op  667.31 MB/s  160 B/op  1 allocs/op
BenchmarkGorillaXOR/noisy_gauges/Encode-4                        308762 ns/op  259.10 MB/s  293504 B/op  6 allocs/op
BenchmarkGorillaXOR/noisy_gauges/StreamDecode-4                  234665 ns/op  340.91 MB/s  160 B/op  1 allocs/op
BenchmarkGorillaXOR/latency_series/Encode-4                      283241 ns/op  282.45 MB/s  293504 B/op  6 allocs/op
BenchmarkGorillaXOR/latency_series/StreamDecode-4                245109 ns/op  326.39 MB/s  160 B/op  1 allocs/op
BenchmarkColumnCodecs/DeltaZigZagInt64/Encode-4                   19704 ns/op  30720 B/op  2 allocs/op
BenchmarkColumnCodecs/DeltaZigZagInt64/StreamDecode-4             67942 ns/op  224 B/op  1 allocs/op
BenchmarkColumnCodecs/RLEInt64/Encode-4                            8348 ns/op  10288 B/op  2 allocs/op
BenchmarkColumnCodecs/RLEInt64/StreamDecode-4                     42087 ns/op  224 B/op  1 allocs/op
BenchmarkColumnCodecs/DictRLEString/Encode-4                     149476 ns/op  93544 B/op  6 allocs/op
BenchmarkColumnCodecs/DictRLEString/StreamDecode-4                29230 ns/op  640 B/op  8 allocs/op
BenchmarkSeekGranularity/Block128-4                                2422 ns/op  64.95 pts-decoded/op  0 B/op  0 allocs/op
BenchmarkSeekGranularity/Block1024-4                              16797 ns/op  510.2 pts-decoded/op  0 B/op  0 allocs/op
BenchmarkSeekGranularity/Block8192-4                             117145 ns/op  4107 pts-decoded/op  0 B/op  0 allocs/op
```
