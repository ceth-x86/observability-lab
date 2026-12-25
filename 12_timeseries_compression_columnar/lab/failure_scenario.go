package lab

import (
	"fmt"
	"io"
	"strings"

	"12_timeseries_compression_columnar/tscompress"
)

// FailureScenarioMetrics summarizes compression breakdown for one scenario in the vendor-benchmark trap drill.
type FailureScenarioMetrics struct {
	Label             string
	Samples           int
	BlockSize         int
	Blocks            int
	TotalBytes        int
	HeaderBytes       int
	HeaderOverheadPct float64
	BytesPerSample    float64
	BitsPerSample     float64
	CompressionRatio  float64
	DegradationVsDemo float64
	XORStats          tscompress.XORStats
	DoDStats          tscompress.DoDStats
	PctZeroXOR        float64
	PctReusedWindow   float64
	PctNewWindow      float64
	PctWideXOR48      float64
	PctNear64XOR56    float64
	PctDoDFallback64  float64
}

// RunFailureScenario reproduces the vendor benchmark trap comparing Gorilla (DoD + XOR)
// on an idealized smooth series vs production noisy gauge and noisy + high-jitter/out-of-order series.
func RunFailureScenario(n, blockSize int, seed int64) ([]FailureScenarioMetrics, error) {
	type scenario struct {
		label string
		ts    []int64
		vals  []float64
	}

	smoothTS, smoothVals := GenerateVendorSmoothSeries(n, seed)
	noisyDS := GenerateNoisyGauges(n, seed+10)
	jitterTS, jitterVals := GenerateNoisyJitteredSeries(n, seed+20)

	scenarios := []scenario{
		{"1. Vendor Demo (smooth, 0ms jitter)", smoothTS, smoothVals},
		{"2. Prod Noisy Gauge (mantissa noise)", noisyDS.Timestamps, noisyDS.Values},
		{"3. Prod Noisy + Jitter/Out-of-Order", jitterTS, jitterVals},
	}

	results := make([]FailureScenarioMetrics, 0, len(scenarios))
	var baselineBytesPerSample float64

	for idx, sc := range scenarios {
		blocks, dodStats, xorStats, err := tscompress.EncodeSeriesBlocks(sc.ts, sc.vals, blockSize)
		if err != nil {
			return nil, err
		}
		totalBytes := 0
		for _, b := range blocks {
			totalBytes += len(b)
		}
		headerBytes := len(blocks) * tscompress.HeaderSize
		bps := float64(totalBytes) / float64(n)
		if idx == 0 {
			baselineBytesPerSample = bps
		}

		xorDenom := float64(xorStats.ZeroXOR + xorStats.ReusedWindow + xorStats.NewWindow)
		if xorDenom == 0 {
			xorDenom = 1
		}
		dodDenom := float64(dodStats.ZeroDoD + dodStats.Bucket7Bit + dodStats.Bucket9Bit + dodStats.Bucket12Bit + dodStats.Bucket64Bit)
		if dodDenom == 0 {
			dodDenom = 1
		}

		results = append(results, FailureScenarioMetrics{
			Label:             sc.label,
			Samples:           n,
			BlockSize:         blockSize,
			Blocks:            len(blocks),
			TotalBytes:        totalBytes,
			HeaderBytes:       headerBytes,
			HeaderOverheadPct: 100.0 * float64(headerBytes) / float64(totalBytes),
			BytesPerSample:    bps,
			BitsPerSample:     bps * 8.0,
			CompressionRatio:  16.0 / bps,
			DegradationVsDemo: bps / baselineBytesPerSample,
			XORStats:          xorStats,
			DoDStats:          dodStats,
			PctZeroXOR:        100.0 * float64(xorStats.ZeroXOR) / xorDenom,
			PctReusedWindow:   100.0 * float64(xorStats.ReusedWindow) / xorDenom,
			PctNewWindow:      100.0 * float64(xorStats.NewWindow) / xorDenom,
			PctWideXOR48:      100.0 * float64(xorStats.WideXOR) / xorDenom,
			PctNear64XOR56:    100.0 * float64(xorStats.FullOrNear64XOR) / xorDenom,
			PctDoDFallback64:  100.0 * float64(dodStats.Bucket64Bit) / dodDenom,
		})
	}
	return results, nil
}

// PrintFailureScenario renders the failure-scenario comparison table and root-cause explanation.
func PrintFailureScenario(w io.Writer, metrics []FailureScenarioMetrics) {
	if len(metrics) == 0 {
		return
	}
	fmt.Fprintf(w, "=== Failure Scenario: The Vendor Benchmark Trap (N=%d points, block_size=%d, raw=16.00 B/sample) ===\n\n",
		metrics[0].Samples, metrics[0].BlockSize)

	hdr := fmt.Sprintf("%-36s %8s %8s %7s %8s %8s %8s %8s %8s %7s",
		"SCENARIO", "B/sample", "b/sample", "RATIO", "VS_DEMO", "XOR_0%", "XOR_11%", "XOR>=48b", "DoD_64b%", "HDR%")
	fmt.Fprintln(w, hdr)
	fmt.Fprintln(w, strings.Repeat("-", len(hdr)))

	for _, m := range metrics {
		fmt.Fprintf(w, "%-36s %8.2f %8.2f %6.2fx %7.2fx %7.1f%% %7.1f%% %7.1f%% %7.1f%% %6.2f%%\n",
			m.Label,
			m.BytesPerSample,
			m.BitsPerSample,
			m.CompressionRatio,
			m.DegradationVsDemo,
			m.PctZeroXOR,
			m.PctNewWindow,
			m.PctWideXOR48,
			m.PctDoDFallback64,
			m.HeaderOverheadPct,
		)
	}

	if len(metrics) >= 3 {
		demo := metrics[0]
		noisy := metrics[1]
		jitter := metrics[2]
		fmt.Fprintln(w)
		fmt.Fprintln(w, "Diagnostic Breakdown:")
		fmt.Fprintf(w, "  1. Smooth Demo Illusion: %.2f B/sample (%.2fx compression). %.1f%% of values hit 1-bit zero-XOR and %.1f%% of DoDs hit 64-bit fallback.\n",
			demo.BytesPerSample, demo.CompressionRatio, demo.PctZeroXOR, demo.PctDoDFallback64)
		fmt.Fprintf(w, "  2. Noisy Mantissa Collapse: %.2f B/sample (%.2fx worse than demo!). Noise in the least-significant mantissa bits forces %.1f%% of XORs to emit wide (>=48-bit) payloads and %.1f%% to open new 11-bit window headers (prefix 11), pushing Gorilla XOR close to raw 64-bit storage.\n",
			noisy.BytesPerSample, noisy.DegradationVsDemo, noisy.PctWideXOR48, noisy.PctNewWindow)
		fmt.Fprintf(w, "  3. Timestamp Disorder Amplification: %.2f B/sample (%.2fx worse than demo!). Irregular scrape jitter + out-of-order arrivals send %.1f%% of timestamps into Gorilla's 68-bit fallback (prefix 1111 + 64b), erasing nearly all compression headroom.\n",
			jitter.BytesPerSample, jitter.DegradationVsDemo, jitter.PctDoDFallback64)
		fmt.Fprintf(w, "  4. Framing & Metadata Tax: Across %d blocks (36B header + CRC32C each), metadata adds %.2f%% overhead on smooth data (%.2f KB) vs %.2f%% on noisy data — a fixed per-block floor that dominates even further if block sizes shrink (e.g., 128 samples).\n",
			demo.Blocks, demo.HeaderOverheadPct, float64(demo.HeaderBytes)/1024.0, noisy.HeaderOverheadPct)
	}
}
