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
	TSBitsPerSample   float64
	ValBitsPerSample  float64
}

// RunFailureScenario reproduces the vendor benchmark trap comparing Gorilla (DoD + XOR)
// on an idealized smooth series vs a production noisy gauge, then adds irregular intervals and
// out-of-order timestamps to the same noisy values, first separately and then together, so that
// the cost of each cause is visible.
func RunFailureScenario(n, blockSize int, seed int64) ([]FailureScenarioMetrics, error) {
	type scenario struct {
		label string
		ts    []int64
		vals  []float64
	}

	smoothTS, smoothVals := GenerateVendorSmoothSeries(n, seed)
	noisyDS := GenerateNoisyGauges(n, seed+10)
	irregularTS := GenerateIrregularTimestamps(n, seed+20, true, false)
	outOfOrderTS := GenerateIrregularTimestamps(n, seed+20, false, true)
	bothTS := GenerateIrregularTimestamps(n, seed+20, true, true)

	scenarios := []scenario{
		{"1. Vendor Demo (smooth, 0ms jitter)", smoothTS, smoothVals},
		{"2. Prod Noisy Gauge (noise, ±10ms)", noisyDS.Timestamps, noisyDS.Values},
		{"3. Noisy + irregular 5-45s intervals", irregularTS, noisyDS.Values},
		{"4. Noisy + 5% out-of-order", outOfOrderTS, noisyDS.Values},
		{"5. Noisy + irregular + out-of-order", bothTS, noisyDS.Values},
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
		dodDenom := float64(dodStats.ZeroDoD + dodStats.Bucket14Bit + dodStats.Bucket17Bit + dodStats.Bucket20Bit + dodStats.Bucket64Bit)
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
			TSBitsPerSample:   float64(dodStats.TotalBits) / float64(n),
			ValBitsPerSample:  float64(xorStats.TotalBits) / float64(n),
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

	hdr := fmt.Sprintf("%-37s %8s %8s %8s %8s %7s %8s %8s %8s %8s",
		"SCENARIO", "B/sample", "b/sample", "TS_b/s", "VAL_b/s", "RATIO", "VS_DEMO", "XOR_0%", "XOR>=48b", "DoD_64b%")
	fmt.Fprintln(w, hdr)
	fmt.Fprintln(w, strings.Repeat("-", len(hdr)))

	for _, m := range metrics {
		fmt.Fprintf(w, "%-37s %8.2f %8.2f %8.2f %8.2f %6.2fx %7.2fx %7.1f%% %7.1f%% %7.1f%%\n",
			m.Label,
			m.BytesPerSample,
			m.BitsPerSample,
			m.TSBitsPerSample,
			m.ValBitsPerSample,
			m.CompressionRatio,
			m.DegradationVsDemo,
			m.PctZeroXOR,
			m.PctWideXOR48,
			m.PctDoDFallback64,
		)
	}

	if len(metrics) >= 5 {
		demo := metrics[0]
		noisy := metrics[1]
		irregular, outOfOrder, both := metrics[2], metrics[3], metrics[4]
		fmt.Fprintln(w)
		fmt.Fprintln(w, "Diagnostic Breakdown:")
		fmt.Fprintf(w, "  1. Smooth Demo Illusion: %.2f B/sample (%.2fx compression). %.1f%% of values hit 1-bit zero-XOR and %.1f%% of DoDs hit 64-bit fallback.\n",
			demo.BytesPerSample, demo.CompressionRatio, demo.PctZeroXOR, demo.PctDoDFallback64)
		fmt.Fprintf(w, "  2. Noisy Mantissa Collapse: %.2f B/sample (%.2fx worse than demo!). Values grow from %.2f to %.2f bits because %.1f%% of XORs need wide (>=48-bit) payloads. The remaining growth is timestamps: ±10ms of jitter moves them from %.2f to %.2f bits, since the narrowest non-zero DoD bucket takes 16.\n",
			noisy.BytesPerSample, noisy.DegradationVsDemo, demo.ValBitsPerSample, noisy.ValBitsPerSample, noisy.PctWideXOR48, demo.TSBitsPerSample, noisy.TSBitsPerSample)
		fmt.Fprintf(w, "  3. Irregular Timestamps: against the exact grid of the demo (%.2f bits per timestamp), irregular intervals alone cost %.2f, 5%% out-of-order points alone cost %.2f, both together %.2f. Out-of-order points add little once the intervals are already irregular.\n",
			demo.TSBitsPerSample, irregular.TSBitsPerSample, outOfOrder.TSBitsPerSample, both.TSBitsPerSample)
		fmt.Fprintf(w, "  4. Framing & Metadata Tax: Across %d blocks (36B header + CRC32C each), metadata adds %.2f%% overhead on smooth data (%.2f KB) vs %.2f%% on noisy data — a fixed per-block floor that dominates even further if block sizes shrink (e.g., 128 samples).\n",
			demo.Blocks, demo.HeaderOverheadPct, float64(demo.HeaderBytes)/1024.0, noisy.HeaderOverheadPct)
	}
}
