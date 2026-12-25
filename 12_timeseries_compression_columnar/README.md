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
    - `10` + 7 bits: `dod ∈ [-63, 64]`
    - `110` + 9 bits: `dod ∈ [-255, 256]`
    - `1110` + 12 bits: `dod ∈ [-2047, 2048]`
    - `1111` + 64 bits: arbitrary fallback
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
4       1     Version      Format version (1)
5       1     CodecID      1=DoD, 2=XOR, 3=VarintU64, 4=VarintI64, 5=DeltaI64,
                           6=RLEI64, 7=RLEStr, 8=DictStr, 9=DictRLEStr, 10=Pair
6       2     Flags        Reserved (must be 0 in v1)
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

---

## Commands

Run from `12_timeseries_compression_columnar/` (or via root `Makefile` targets):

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

Measured on Linux `amd64` (AMD EPYC-Genoa, Go 1.27.5, `N = 100,000` points per series, `block_size = 1024`, all sizes include 36-byte headers + CRC32C):

### 1. Compression Matrix (`go run ./cmd/benchreport`)

```text
DATASET            CODEC             LOG B/S  CMP b/s   RATIO ENC ns/s ENC smp/s ENC KB/op DEC ns/s DEC smp/s  DEC B/op D_ALLOC
-------------------------------------------------------------------------------------------------------------------------------
smooth_counters    pair-dod-xor        16.00    24.91   5.14x     29.7     33.7M    1206.7     36.1     27.7M      6880       2
smooth_counters    gorilla-dod-ts       8.00     9.20   6.96x     11.9     83.7M     381.2     12.1     82.5M     15680      98
smooth_counters    gorilla-xor-f64      8.00    15.96   4.01x     16.3     61.5M     528.5     14.4     69.5M     15680      98
smooth_counters    delta-zigzag-i64     8.00     8.30   7.71x      3.0    332.3M     307.9      5.6    179.6M     21952      98
noisy_gauges       pair-dod-xor        16.00    65.54   1.95x     42.9     23.3M    5029.7     43.8     22.8M      6880       2
noisy_gauges       gorilla-dod-ts       8.00     9.20   6.96x     12.3     81.5M     381.2     12.6     79.6M     15680      98
noisy_gauges       gorilla-xor-f64      8.00    56.59   1.13x     32.9     30.4M    3757.5     23.3     43.0M     15680      98
sparse_events      pair-dod-xor        16.00    68.84   1.86x     40.8     24.5M    5264.1     34.4     29.0M      6880       2
sparse_events      gorilla-dod-ts       8.00    66.56   0.96x     36.3     27.6M    4141.2     26.5     37.7M     15680      98
sparse_events      gorilla-xor-f64      8.00     2.52  25.35x      5.2    192.1M     254.8      5.2    190.9M     15680      98
sparse_events      varint-zigzag-i64    8.00     8.28   7.73x      2.7    366.9M     307.9      4.1    246.5M     21952      98
sparse_events      rle-i64              8.00     1.44  44.33x      1.6    639.6M     118.7      4.0    249.7M     21952      98
constants          pair-dod-xor        16.00     2.50  51.16x      5.0    199.4M     390.1     13.2     75.5M      6880       2
constants          gorilla-dod-ts       8.00     1.41  45.46x      2.5    396.1M     130.8      6.0    165.8M     15680      98
constants          gorilla-xor-f64      8.00     1.34  47.59x      2.5    393.0M     239.0      4.9    202.8M     15680      98
constants          rle-i64              8.00     0.31 209.31x      1.0   1028.8M     104.9      4.1    246.3M     21952      98
constants(labels)  rle-string          58.64     1.24 379.28x      4.0    247.9M     409.0      2.5    408.0M     28096     292
constants(labels)  dict-string         58.64     9.20  51.01x     15.1     66.2M    1249.4      4.3    231.6M     30880     386
constants(labels)  dict-rle-string     58.64     1.24 378.16x     15.3     65.3M     999.2      2.7    367.6M     30880     386
latency_series     pair-dod-xor        16.00    67.13   1.91x     55.6     18.0M    5039.7     39.8     25.1M      6880       2
latency_series     gorilla-dod-ts       8.00     9.34   6.85x     11.9     84.2M     381.2     12.7     78.5M     15680      98
latency_series     gorilla-xor-f64      8.00    58.04   1.10x     44.0     22.8M    3757.5     25.4     39.4M     15680      98
latency_series     delta-zigzag-i64     8.00    21.29   3.01x      6.8    146.6M     782.5      9.6    104.4M     21952      98
latency_series     varint-zigzag-i64    8.00    24.01   2.67x      4.8    208.0M     791.4      6.0    166.2M     21952      98
```

### 2. Seek Granularity Trade-Off (`128` vs `1024` vs `8192`)

```text
BLOCK_SZ     BLOCKS TOTAL_BYTES  HDR_OVHD%  b/sample   RATIO AVG_SEEK_NS  AVG_DECODED  ALLOCS/SK
------------------------------------------------------------------------------------------------
128             782      329605      8.54%     26.37   4.85x        2447         64.3          0
1024             98      311339      1.13%     24.91   5.14x       16788        509.0          0
8192             13      355373      0.13%     28.43   4.50x      131331       4013.7          0
```

> **Key engineering insight:** Moving from `128` to `1024` drops block header overhead from `8.54%` to `1.13%` and improves density (`26.37` → `24.91 b/sample`), at the cost of `~7x` slower seeks (`64` → `509` decoded points). Pushing further to `8192` not only makes seeks `~54x` slower (`4,014` decoded points), it also *hurts* Gorilla XOR density (`28.43 b/sample`) because Gorilla's `(prevLeading, prevTrailing)` window monotonically widens on counter resets and exponent carries and cannot shrink until a new block starts.

### 3. Failure Scenario: The Vendor Benchmark Trap (`go run ./cmd/benchreport --failure-scenario`)

```text
SCENARIO                             B/sample b/sample   RATIO  VS_DEMO   XOR_0%  XOR_11% XOR>=48b DoD_64b%    HDR%
-------------------------------------------------------------------------------------------------------------------
1. Vendor Demo (smooth, 0ms jitter)      1.23     9.86  12.98x    1.00x    33.2%     9.1%     0.0%     0.0%   2.86%
2. Prod Noisy Gauge (mantissa noise)     8.18    65.46   1.96x    6.64x     0.0%     0.9%    99.9%     0.0%   0.43%
3. Prod Noisy + Jitter/Out-of-Order     15.01   120.09   1.07x   12.18x     0.0%     0.8%    99.9%    91.3%   0.24%
```

- **Mantissa noise** defeats Gorilla XOR: `99.9%` of samples emit wide (`≥48-bit`) XOR payloads, degrading storage efficiency **6.64×** (`1.23` → `8.18 B/sample`).
- **Irregular / out-of-order timestamps** defeat Gorilla DoD: `91.3%` of timestamps fall into the 68-bit fallback (`1111` + 64 bits), pushing total storage to `15.01 B/sample` (**12.18× worse**, nearly uncompressed `16 B/sample`).

### 4. Standard Go Benchmarks (`go test -run '^$' -bench=. -benchmem ./...`)

```text
BenchmarkDoDTimestamps/Encode-2                        117912 ns/op   678.47 MB/s    36096 B/op   3 allocs/op
BenchmarkDoDTimestamps/StreamDecode-2                  124400 ns/op   643.09 MB/s      160 B/op   1 allocs/op
BenchmarkGorillaXOR/smooth_counters/Encode-2           140561 ns/op   569.15 MB/s    40960 B/op   2 allocs/op
BenchmarkGorillaXOR/smooth_counters/StreamDecode-2     138158 ns/op   579.05 MB/s      160 B/op   1 allocs/op
BenchmarkGorillaXOR/noisy_gauges/Encode-2              268648 ns/op   297.79 MB/s   293504 B/op   6 allocs/op
BenchmarkGorillaXOR/noisy_gauges/StreamDecode-2        267610 ns/op   298.94 MB/s      160 B/op   1 allocs/op
BenchmarkColumnCodecs/DeltaZigZagInt64/Encode-2         19223 ns/op                  30720 B/op   2 allocs/op
BenchmarkColumnCodecs/DeltaZigZagInt64/StreamDecode-2   40487 ns/op                    224 B/op   1 allocs/op
BenchmarkColumnCodecs/RLEInt64/Encode-2                  8123 ns/op                  10288 B/op   2 allocs/op
BenchmarkColumnCodecs/RLEInt64/StreamDecode-2           33030 ns/op                    224 B/op   1 allocs/op
BenchmarkColumnCodecs/DictRLEString/Encode-2           142563 ns/op                  93544 B/op   6 allocs/op
BenchmarkColumnCodecs/DictRLEString/StreamDecode-2      30830 ns/op                    640 B/op   8 allocs/op
BenchmarkSeekGranularity/Block128-2                      2445 ns/op    64.95 pts-decoded/op   0 B/op   0 allocs/op
BenchmarkSeekGranularity/Block1024-2                    16353 ns/op   509.9 pts-decoded/op    0 B/op   0 allocs/op
BenchmarkSeekGranularity/Block8192-2                   119743 ns/op   4084 pts-decoded/op     0 B/op   0 allocs/op
```
