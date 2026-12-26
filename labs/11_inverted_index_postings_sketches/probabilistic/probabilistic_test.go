package probabilistic

import (
	"fmt"
	"math"
	"testing"
)

func TestBloomFilter_ZeroFalseNegativesAndBoundedFPR(t *testing.T) {
	n := uint64(50000)
	targetFPR := 0.02
	bf, err := NewBloomFilter(n, targetFPR)
	if err != nil {
		t.Fatal(err)
	}

	// 1. Insert n keys
	for i := range n {
		key := fmt.Sprintf("series_key_%d", i)
		bf.Add([]byte(key))
	}

	// 2. Verify NO FALSE NEGATIVES
	for i := range n {
		key := fmt.Sprintf("series_key_%d", i)
		if !bf.Contains([]byte(key)) {
			t.Fatalf("false negative for key: %s", key)
		}
	}

	// 3. Measure empirical False Positive Rate with disjoint keys
	testQueries := 50000
	falsePositives := 0
	for i := range testQueries {
		key := fmt.Sprintf("absent_series_key_%d", i)
		if bf.Contains([]byte(key)) {
			falsePositives++
		}
	}

	empiricalFPR := float64(falsePositives) / float64(testQueries)
	t.Logf("Bloom Filter: theoretical FPR=%.4f, empirical FPR=%.4f (FP count: %d/%d, bits: %d, memory: %d bytes)",
		bf.TheoreticalFPR(), empiricalFPR, falsePositives, testQueries, bf.Bits(), bf.MemoryBytes())

	// Empirical FPR should not drastically exceed target (allow safety factor of 1.5x)
	if empiricalFPR > targetFPR*1.5 {
		t.Fatalf("empirical FPR %.4f significantly exceeds target %.4f", empiricalFPR, targetFPR)
	}
}

func TestHyperLogLog_AccuracyAndMerge(t *testing.T) {
	hll, err := NewHyperLogLog(14) // ~0.81% standard error
	if err != nil {
		t.Fatal(err)
	}

	distinctCount := 100000
	for i := range distinctCount {
		key := fmt.Sprintf("unique_label_series_%d", i)
		hll.Add([]byte(key))
	}

	est := hll.Count()
	relError := math.Abs(float64(est)-float64(distinctCount)) / float64(distinctCount)
	t.Logf("HLL: true=%d, estimate=%d, relative error=%.3f%% (SE=%.3f%%, memory=%d bytes)",
		distinctCount, est, relError*100, hll.StandardError()*100, hll.MemoryBytes())

	// Error should be well within 3 * StandardError (~2.4%)
	if relError > 3*hll.StandardError() {
		t.Fatalf("relative error %.4f exceeds 3 * SE (%.4f)", relError, 3*hll.StandardError())
	}

	// Test Merge
	hll1, _ := NewHyperLogLog(14)
	hll2, _ := NewHyperLogLog(14)
	for i := 0; i < 5000; i++ {
		hll1.Add([]byte(fmt.Sprintf("item_%d", i)))
	}
	for i := 3000; i < 8000; i++ {
		hll2.Add([]byte(fmt.Sprintf("item_%d", i)))
	}
	if err := hll1.Merge(hll2); err != nil {
		t.Fatal(err)
	}

	mergedEst := hll1.Count()
	mergedTrue := 8000
	mergedErr := math.Abs(float64(mergedEst)-float64(mergedTrue)) / float64(mergedTrue)
	if mergedErr > 0.05 {
		t.Fatalf("merged estimate %d too far from true %d (error: %.3f)", mergedEst, mergedTrue, mergedErr)
	}
}

func TestCountMinSketch_HeavyHitters(t *testing.T) {
	cms, err := NewCountMinSketch(0.001, 0.01)
	if err != nil {
		t.Fatal(err)
	}

	cms.Add([]byte("job=api"), 10000)
	cms.Add([]byte("job=worker"), 500)
	cms.Add([]byte("job=payment"), 20)

	estApi := cms.Estimate([]byte("job=api"))
	estWorker := cms.Estimate([]byte("job=worker"))
	estPayment := cms.Estimate([]byte("job=payment"))
	estNone := cms.Estimate([]byte("job=nonexistent"))

	if estApi < 10000 {
		t.Fatalf("underestimated job=api: %d", estApi)
	}
	if estWorker < 500 {
		t.Fatalf("underestimated job=worker: %d", estWorker)
	}
	if estPayment < 20 {
		t.Fatalf("underestimated job=payment: %d", estPayment)
	}
	if estNone > 100 {
		t.Fatalf("unreasonable estimate for absent item: %d", estNone)
	}
}
