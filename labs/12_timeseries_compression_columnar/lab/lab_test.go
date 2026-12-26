package lab

import (
	"bytes"
	"testing"
	"time"
)

func TestGeneratorsDeterministic(t *testing.T) {
	d1 := GenerateAllDatasets(500, 42)
	d2 := GenerateAllDatasets(500, 42)
	if len(d1) != 5 {
		t.Fatalf("expected 5 datasets, got %d", len(d1))
	}
	for i := range d1 {
		if d1[i].Name != d2[i].Name || len(d1[i].Timestamps) != 500 {
			t.Fatalf("dataset %d mismatch", i)
		}
		for j := 0; j < 500; j++ {
			if d1[i].Timestamps[j] != d2[i].Timestamps[j] || d1[i].Values[j] != d2[i].Values[j] {
				t.Fatalf("dataset %s not deterministic at idx %d", d1[i].Name, j)
			}
		}
	}
}

func TestCompressionMatrixAndSeekGranularity(t *testing.T) {
	datasets := GenerateAllDatasets(4096, 42)
	rows, err := RunCompressionMatrix(datasets, 1024, 5*time.Millisecond)
	if err != nil {
		t.Fatalf("RunCompressionMatrix: %v", err)
	}
	if len(rows) < 15 {
		t.Fatalf("expected >= 15 benchmark rows, got %d", len(rows))
	}

	seekRows, err := RunSeekGranularity(datasets[0], []int{128, 1024, 8192}, 100, 42)
	if err != nil {
		t.Fatalf("RunSeekGranularity: %v", err)
	}
	if len(seekRows) != 3 {
		t.Fatalf("expected 3 seek rows, got %d", len(seekRows))
	}
	// Smaller blocks must decode fewer points per seek than larger blocks.
	if seekRows[0].AvgPointsDecoded >= seekRows[1].AvgPointsDecoded {
		t.Fatalf("expected blockSize 128 avg decoded (%.1f) < blockSize 1024 (%.1f)",
			seekRows[0].AvgPointsDecoded, seekRows[1].AvgPointsDecoded)
	}

	var buf bytes.Buffer
	PrintBenchmarkTable(&buf, rows, 4096, 1024)
	PrintSeekGranularityTable(&buf, datasets[0].Name, seekRows, 100)
	if buf.Len() == 0 {
		t.Fatal("expected non-empty formatted report")
	}
}

func TestFailureScenarioShowsDegradation(t *testing.T) {
	metrics, err := RunFailureScenario(10_000, 1024, 42)
	if err != nil {
		t.Fatalf("RunFailureScenario: %v", err)
	}
	if len(metrics) != 5 {
		t.Fatalf("expected 5 scenarios, got %d", len(metrics))
	}
	// Verify noisy gauge degrades by at least 4x vs vendor demo, and noisy+irregular+out-of-order degrades even further (>5x).
	if metrics[1].DegradationVsDemo < 4.0 {
		t.Fatalf("expected noisy gauge degradation >= 4x vs demo, got %.2fx (demo=%.2f B/s, noisy=%.2f B/s)",
			metrics[1].DegradationVsDemo, metrics[0].BytesPerSample, metrics[1].BytesPerSample)
	}
	if metrics[4].DegradationVsDemo < 5.0 {
		t.Fatalf("expected noisy+irregular+out-of-order degradation >= 5x vs demo, got %.2fx", metrics[4].DegradationVsDemo)
	}

	var buf bytes.Buffer
	PrintFailureScenario(&buf, metrics)
	if buf.Len() == 0 {
		t.Fatal("expected non-empty failure scenario report")
	}
}
