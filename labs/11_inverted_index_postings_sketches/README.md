# Inverted Index, Postings Lists, Bloom Filters & Cardinality Sketches

A production-grade Go storage-engine indexing module, probabilistic data structures library, 10,000,000-series benchmark laboratory, and CLI cardinality analyzer modeling TSDB internals from Prometheus (`tsdb/index`) and VictoriaMetrics (`lib/storage/index_db.go`).

---

## Architectural Mechanisms

### 1. Inverted Index and Multi-Way Postings Leapfrogging (`index/`)
Time-series databases identify millions of metric streams via label sets (`{__name__="http_requests_total", env="prod", status="200"}`).
- **SeriesID:** Packed 32-bit unsigned integers (`uint32`) supporting up to 4.29 billion distinct series with minimal memory footprint (4 bytes per posting entry).
- **Postings List:** Sorted arrays of `SeriesID` with galloping (exponential) search + binary search in `Seek(target)`.
- **Multi-Way Intersection (`Intersect`):** Coordinates multiple cursor iterators using a leapfrogging / zigzag algorithm. Instead of scanning entire lists, the smallest matching postings list acts as the driving cursor, advancing peer cursors via `Seek(maxCandidate)`.
- **Deduplicated Union (`Union`):** Multi-way K-stream merge using a min-heap in $O(N \log K)$ time.

```mermaid
flowchart TD
    Query["PromQL Selector: {env='prod', status='503', tenant='rare'}"]
    
    Query --> Order["Selectivity Planner<br/>(Sort by Cardinality Ascending)"]
    
    Order --> L1["1. tenant='rare' (100 series) <-- Driving Iterator"]
    Order --> L2["2. status='503' (100,000 series)"]
    Order --> L3["3. env='prod' (8,000,000 series)"]
    
    L1 --> Leapfrog["Leapfrog Intersect via Seek()"]
    L2 --> Leapfrog
    L3 --> Leapfrog
    
    Leapfrog --> Res["Result: Exact Matches (O(1) Intermediate Buffer)"]

    style L1 fill:#d4edda,stroke:#28a745,color:#155724
    style L3 fill:#f8d7da,stroke:#dc3545,color:#721c24
```

---

### 2. Probabilistic Data Structures (`probabilistic/`)

#### A. Optimal Bloom Filter (`probabilistic/bloom.go`)
Avoids expensive disk lookups for non-existent label pairs:
- **Bit Array ($m$):** $m = -\frac{n \ln p}{(\ln 2)^2}$
- **Hash Functions ($k$):** $k = \frac{m}{n} \ln 2$
- **Kirsch-Mitzenmacher Optimization:** Generates $k$ distinct hash positions from a single 64-bit hash:
  $$g_i(x) = (h_1(x) + i \cdot h_2(x)) \pmod m$$

#### B. HyperLogLog Cardinality Sketch (`probabilistic/hll.go`)
Calculates the count-distinct metric of streaming series with fixed memory:
- **Precision $p = 14$:** $m = 2^{14} = 16,384$ registers (exact 16.00 KB memory footprint).
- **Standard Error:** $\text{SE} \approx \frac{1.04}{\sqrt{m}} \approx 0.81\%$.
- **Harmonic Mean & Small-Range Correction:** Uses Linear Counting when raw estimates fall below $2.5 \cdot m$.
- **Mergeability:** Merging two HLL instances takes $O(m)$ by taking register maximums ($\max(M_1[j], M_2[j])$).

#### C. Count-Min Sketch (`probabilistic/cms.go`)
Sublinear space frequency estimator for discovering high-cardinality label pairs (heavy hitters):
- **Dimensions:** Width $w = \lceil e / \epsilon \rceil$, Depth $d = \lceil \ln(1 / \delta) \rceil$.
- Guarantees $\text{TrueCount} \le \text{Estimate} \le \text{TrueCount} + \epsilon \cdot N$ with probability $1 - \delta$.

---

## 10,000,000 Synthetic Series Laboratory (`lab/`)

The laboratory models a high-scale TSDB index containing 10 million series exhibiting Zipfian label skew:

### 1. Matcher Selectivity & Postings Order Benchmark

| Intersection Strategy | Driving Cursor Size | Total Tested Series | Matched Series | Execution Time | Speedup |
|---|---|---|---|---|---|
| **Naive Order** (`env="prod"` -> `status="503"` -> `tenant="rare"`) | 8,000,000 | 10,000,000 | 1 | 3.71 ms | 1.0x |
| **Selectivity-Ordered** (`tenant="rare"` -> `status="503"` -> `env="prod"`) | 100 | 10,000,000 | 1 | 1.91 ms | **1.94x** |

### 2. Exact Set vs HyperLogLog (10M Series Stream)

| Cardinality Strategy | Distinct Estimate | True Value | Relative Error | Memory Footprint | Throughput |
|---|---|---|---|---|---|
| **Exact Hash Set** (`map[string]struct{}`) | 10,000,000 | 10,000,000 | 0.00% | **~457.76 MB** | ~18 M items/s |
| **HyperLogLog ($p=14$)** | 10,106,860 | 10,000,000 | **1.07%** | **16.00 KB** | **308.01 M items/s** |

> [!NOTE]
> HyperLogLog reduces memory requirements by a factor of **28,600x** while maintaining ~1% estimation precision.

### 3. Bloom Filter Empirical Verification (10M Capacity, Target FPR = 1.00%)

- **Bit Array:** 95,850,584 bits (11.43 MB).
- **Hash Functions:** $k = 7$.
- **Items Inserted:** 10,000,000 in 119 ms (84.21 M items/s).
- **Theoretical FPR:** $1.004\%$.
- **Empirical FPR:** **$0.993\%$** (993 false positives across 100,000 absent keys).

---

## Failure Scenario: Regex Expansion OOM vs Streaming Execution

### The Failure Mechanism:
A query containing a broad regex matcher (e.g. `{env="prod", status=~"2..", tenant="tenant_rare"}`):
1. **The Naive Flaw:** The query planner expands `status=~"2.."` and materializes all 9,500,050 matching SeriesIDs into an intermediate slice in the Go heap.
   - **Allocated Memory:** **36.24 MB per query**.
   - **Failure Blast Radius:** Under 50 concurrent queries, allocating gigabytes of transient heap induces severe GC thrashing and causes worker process OOM.
2. **The Streaming Fix:** The query planner reorders predicates by estimated selectivity. `tenant="tenant_rare"` (100 series) acts as the driving iterator, testing each candidate against `status` and `env` via streaming `Seek()`:
   - **Allocated Memory:** **1.14 KB** ($O(1)$ intermediate buffer).
   - **Zero OOM risk**.

---

## Standalone Cardinality Tool CLI (`cmd/cardinality-tool/`)

The cardinality analyzer processes series streams, estimates per-dimension unique values via HLL, discovers heavy hitters via Count-Min Sketch, and computes the Index Cost Model:

```bash
go run ./labs/11_inverted_index_postings_sketches/cmd/cardinality-tool -series 500000 -top 5
```

### Sample Output:
```text
LABEL NAME       EST. UNIQUE VALUES   POSTINGS ENTRIES  EST. INDEX SIZE     ASSESSMENT
----------------------------------------------------------------------------------------------------------
customer_id                  499824             500000          9.53 MB HIGH CARDINALITY!
endpoint                        200             500000          1.91 MB        bounded
job                              40             500000          1.91 MB        bounded
status                            3             500000          1.91 MB low-cardinality

TOP 5 HEAVY HITTERS (Identified via Count-Min Sketch)
----------------------------------------------------------------------------------------------------------
status=200                                     480112             96.02%
env=prod                                       400109             80.02%
region=us-east-1                               285918             57.18%
```

---

## Running Module Tests and Labs

```bash
# Run all unit tests
make test-week11

# Run the 10-million series benchmark lab & failure drill
make lab-week11

# Run probabilistic data structures benchmarks
make bench-week11
```
