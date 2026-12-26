package lab

import (
	"math"
	"math/rand"
)

// Dataset represents a synthetic telemetry dataset for compression benchmarking.
type Dataset struct {
	Name        string
	Description string
	Timestamps  []int64
	Values      []float64
	IntValues   []int64  // optional integer representation (e.g. counters, constants, latency µs)
	Labels      []string // optional string column (e.g. low-cardinality labels)
}

const baseTimestampMs int64 = 1_735_000_000_000 // 2024-12-24T00:00:00Z in ms

// GenerateAllDatasets deterministically generates all 5 required benchmark datasets.
func GenerateAllDatasets(n int, seed int64) []Dataset {
	return []Dataset{
		GenerateSmoothCounters(n, seed+1),
		GenerateNoisyGauges(n, seed+2),
		GenerateSparseEvents(n, seed+3),
		GenerateConstants(n, seed+4),
		GenerateLatencySeries(n, seed+5),
	}
}

// 1. Smooth counters: regular 15s interval + ±10ms jitter, monotonic growth with rare resets.
func GenerateSmoothCounters(n int, seed int64) Dataset {
	rng := rand.New(rand.NewSource(seed))
	ts := make([]int64, n)
	vals := make([]float64, n)
	ints := make([]int64, n)

	var counter int64 = 1_000
	for i := 0; i < n; i++ {
		jitter := rng.Int63n(21) - 10 // [-10, +10] ms
		ts[i] = baseTimestampMs + int64(i)*15_000 + jitter

		// Rare counter reset roughly every 20,000 samples (e.g., pod restart).
		if i > 0 && i%20_000 == 0 {
			counter = 0
		} else {
			counter += 10 + rng.Int63n(16) // smooth +10..+25 increment
		}
		ints[i] = counter
		vals[i] = float64(counter)
	}

	return Dataset{
		Name:        "smooth_counters",
		Description: "15s ±10ms timestamps, monotonic counter with periodic resets",
		Timestamps:  ts,
		Values:      vals,
		IntValues:   ints,
	}
}

// 2. Noisy gauges: high-entropy float64 with continuous noise in low mantissa bits.
func GenerateNoisyGauges(n int, seed int64) Dataset {
	rng := rand.New(rand.NewSource(seed))
	ts := make([]int64, n)
	vals := make([]float64, n)

	for i := 0; i < n; i++ {
		jitter := rng.Int63n(21) - 10
		ts[i] = baseTimestampMs + int64(i)*15_000 + jitter

		// High-entropy float64: smooth carrier + high-precision Gaussian noise in mantissa LSBs.
		carrier := 55.0 + 18.5*math.Sin(float64(i)*0.013)
		noise := rng.NormFloat64()*2.718281828459 + (rng.Float64()-0.5)*1e-6
		vals[i] = carrier + noise
	}

	return Dataset{
		Name:        "noisy_gauges",
		Description: "15s ±10ms timestamps, high-entropy float64 with low-bit mantissa noise",
		Timestamps:  ts,
		Values:      vals,
	}
}

// 3. Sparse events: rare bursts with large irregular gaps and zeros between spikes.
func GenerateSparseEvents(n int, seed int64) Dataset {
	rng := rand.New(rand.NewSource(seed))
	ts := make([]int64, n)
	vals := make([]float64, n)
	ints := make([]int64, n)

	curTS := baseTimestampMs
	burstRem := 0
	for i := 0; i < n; i++ {
		if i > 0 {
			if burstRem > 0 {
				// Inside a burst: short irregular gaps (500ms .. 5s)
				curTS += 500 + rng.Int63n(4_500)
			} else {
				// Quiet interval: large irregular gaps (60s .. 1800s)
				curTS += 60_000 + rng.Int63n(1_740_000)
			}
		}
		ts[i] = curTS

		if burstRem == 0 && rng.Float64() < 0.01 {
			burstRem = 3 + rng.Intn(8) // 3..10 events per burst
		}
		if burstRem > 0 {
			v := int64(1 + rng.Intn(50))
			ints[i] = v
			vals[i] = float64(v)
			burstRem--
		} else {
			ints[i] = 0
			vals[i] = 0.0
		}
	}

	return Dataset{
		Name:        "sparse_events",
		Description: "Irregular multi-minute gaps with ~5% burst events and zeros between",
		Timestamps:  ts,
		Values:      vals,
		IntValues:   ints,
	}
}

// 4. Constants: constant numeric values and repeating low-cardinality string labels.
func GenerateConstants(n int, seed int64) Dataset {
	rng := rand.New(rand.NewSource(seed))
	ts := make([]int64, n)
	vals := make([]float64, n)
	ints := make([]int64, n)
	labels := make([]string, n)

	labelPool := []string{
		"env=prod,region=us-east-1,service=checkout-api,status=200",
		"env=prod,region=us-west-2,service=checkout-api,status=200",
		"env=prod,region=eu-central-1,service=payment-worker,status=200",
		"env=prod,region=us-east-1,service=inventory-svc,status=200",
		"env=staging,region=us-east-1,service=checkout-api,status=200",
		"env=prod,region=us-east-1,service=checkout-api,status=503",
	}

	curLabel := labelPool[0]
	runLeft := 0
	for i := 0; i < n; i++ {
		ts[i] = baseTimestampMs + int64(i)*15_000 // exact 15s grid
		vals[i] = 42.0
		ints[i] = 42

		if runLeft == 0 {
			curLabel = labelPool[rng.Intn(len(labelPool))]
			runLeft = 250 + rng.Intn(1250) // long repeating runs of low-cardinality labels
		}
		labels[i] = curLabel
		runLeft--
	}

	return Dataset{
		Name:        "constants",
		Description: "Exact 15s timestamps, constant 42.0 values, low-cardinality string labels",
		Timestamps:  ts,
		Values:      vals,
		IntValues:   ints,
		Labels:      labels,
	}
}

// 5. Realistic latency series: heavy-tailed log-normal distribution + rare p99 spikes.
func GenerateLatencySeries(n int, seed int64) Dataset {
	rng := rand.New(rand.NewSource(seed))
	ts := make([]int64, n)
	vals := make([]float64, n)
	ints := make([]int64, n)

	// Log-normal: median = exp(3.1) ≈ 22.2 ms, sigma = 0.55
	const mu = 3.1
	const sigma = 0.55

	for i := 0; i < n; i++ {
		jitter := rng.Int63n(41) - 20 // ±20ms
		ts[i] = baseTimestampMs + int64(i)*15_000 + jitter

		latMs := math.Exp(mu + sigma*rng.NormFloat64())
		// 1% p99 tail spikes (10x..30x normal latency)
		if rng.Float64() < 0.01 {
			latMs *= 10.0 + rng.Float64()*20.0
		}
		vals[i] = latMs
		ints[i] = int64(math.Round(latMs * 1000.0)) // microseconds
	}

	return Dataset{
		Name:        "latency_series",
		Description: "15s ±20ms timestamps, log-normal latency (ms) with 1% p99 tail spikes",
		Timestamps:  ts,
		Values:      vals,
		IntValues:   ints,
	}
}

// GenerateVendorSmoothSeries creates an idealized vendor-benchmark series:
// exact 15s intervals (zero jitter) and a smooth integer-stepped counter/gauge
// matching the canonical ~1.4-1.7 B/sample Gorilla headline benchmark.
func GenerateVendorSmoothSeries(n int, seed int64) ([]int64, []float64) {
	rng := rand.New(rand.NewSource(seed))
	ts := make([]int64, n)
	vals := make([]float64, n)

	val := 10_000.0
	for i := 0; i < n; i++ {
		ts[i] = baseTimestampMs + int64(i)*15_000 // exact 15s, 0 jitter
		// Smooth small integer increments (~33% unchanged, ~67% +1..+4): ~1.5 B/sample in Gorilla.
		if rng.Intn(3) != 0 {
			val += float64(1 + rng.Intn(4))
		}
		vals[i] = val
	}
	return ts, vals
}

// GenerateIrregularTimestamps creates timestamps with up to two independent problems:
// irregular 5s..45s intervals (otherwise an exact 15s grid) and 5% of points shifted 10s..120s back.
// Each problem has its own random stream, so switching one off does not change the other.
func GenerateIrregularTimestamps(n int, seed int64, irregular, outOfOrder bool) []int64 {
	steps := rand.New(rand.NewSource(seed))
	shifts := rand.New(rand.NewSource(seed + 999))

	ts := make([]int64, n)
	cur := baseTimestampMs
	for i := 0; i < n; i++ {
		step := int64(15_000)
		if irregular {
			step = 5_000 + steps.Int63n(40_000)
		}
		cur += step
		ts[i] = cur
		if outOfOrder && i > 2 && shifts.Float64() < 0.05 {
			ts[i] -= 10_000 + shifts.Int63n(110_000)
		}
	}
	return ts
}
