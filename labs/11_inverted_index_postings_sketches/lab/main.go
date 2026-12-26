package main

import (
	"fmt"
	"math"
	"os"
	"time"

	"11_inverted_index_postings_sketches/index"
	"11_inverted_index_postings_sketches/probabilistic"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	fmt.Println("==========================================================================================================")
	fmt.Println("LAB 11: 10,000,000 SERIES INDEX, POSTINGS INTERSECTION, BLOOM FILTER & SKETCHES")
	fmt.Println("==========================================================================================================")

	// Step 1: Generate 10M synthetic series dataset
	t0 := time.Now()
	fmt.Printf("Generating 10,000,000 synthetic series postings with Zipfian skew... ")
	ds := Generate10MDataset()
	fmt.Printf("Done in %s\n", time.Since(t0).Round(time.Millisecond))
	fmt.Printf("Dataset summary:\n")
	fmt.Printf("  Total series:   %d\n", ds.TotalSeries)
	fmt.Printf("  env=prod:       %d (%.1f%%)\n", len(ds.EnvProd), float64(len(ds.EnvProd))/float64(ds.TotalSeries)*100)
	fmt.Printf("  status=200:     %d (%.1f%%)\n", len(ds.Status200), float64(len(ds.Status200))/float64(ds.TotalSeries)*100)
	fmt.Printf("  status=503:     %d (%.1f%%)\n", len(ds.Status503), float64(len(ds.Status503))/float64(ds.TotalSeries)*100)
	fmt.Printf("  tenant_rare:    %d (%.4f%%)\n", len(ds.TenantRare), float64(len(ds.TenantRare))/float64(ds.TotalSeries)*100)

	// Step 2: Postings order and matcher selectivity experiment
	fmt.Println("\n----------------------------------------------------------------------------------------------------------")
	fmt.Println("EXPERIMENT 1: POSTINGS INTERSECTION ORDER & SELECTIVITY ON 10M SERIES")
	fmt.Println("Query: {env=\"prod\", status=\"503\", tenant=\"tenant_rare\"}")
	fmt.Println("----------------------------------------------------------------------------------------------------------")

	// Order A: Naive order starting from broadest list (env=prod: 8,000,000)
	tA := time.Now()
	qA := index.Intersect(
		index.NewListPostings(ds.EnvProd),
		index.NewListPostings(ds.Status503),
		index.NewListPostings(ds.TenantRare),
	)
	resA, _ := index.ExpandPostings(qA)
	durA := time.Since(tA)

	// Order B: Selectivity-optimized order starting from rarest list (tenant_rare: 100)
	tB := time.Now()
	qB := index.Intersect(
		index.NewListPostings(ds.TenantRare),
		index.NewListPostings(ds.Status503),
		index.NewListPostings(ds.EnvProd),
	)
	resB, _ := index.ExpandPostings(qB)
	durB := time.Since(tB)

	speedup := float64(durA.Nanoseconds()) / float64(durB.Nanoseconds())
	fmt.Printf("%-36s %12s %14s %12s\n", "INTERSECTION STRATEGY", "MATCHED", "EXECUTION TIME", "SPEEDUP")
	fmt.Println("----------------------------------------------------------------------------------------------------------")
	fmt.Printf("%-36s %12d %14s %12.1fx\n", "Naive (Broad First: 8M -> 100k -> 100)", len(resA), durA, 1.0)
	fmt.Printf("%-36s %12d %14s %12.1fx\n", "Optimized (Rarest First: 100 -> 100k -> 8M)", len(resB), durB, speedup)
	fmt.Println("----------------------------------------------------------------------------------------------------------")

	// Step 3: Exact Cardinality vs HyperLogLog on 10M Series
	fmt.Println("\n----------------------------------------------------------------------------------------------------------")
	fmt.Println("EXPERIMENT 2: EXACT SET VS HYPERLOGLOG (10,000,000 DISTINCT SERIES)")
	fmt.Println("----------------------------------------------------------------------------------------------------------")

	hll, _ := probabilistic.NewHyperLogLog(14) // 16 KB memory, ~0.81% SE
	tHLL := time.Now()
	for id := uint32(1); id <= TotalDatasetSeries; id++ {
		// Feed series ID as 4-byte key
		var b [4]byte
		b[0] = byte(id)
		b[1] = byte(id >> 8)
		b[2] = byte(id >> 16)
		b[3] = byte(id >> 24)
		hll.Add(b[:])
	}
	durHLL := time.Since(tHLL)
	hllEst := hll.Count()
	hllErr := math.Abs(float64(hllEst)-float64(TotalDatasetSeries)) / float64(TotalDatasetSeries) * 100

	// Exact set estimation for 10M keys
	exactMemoryMB := float64(TotalDatasetSeries*48) / (1024 * 1024) // ~48 bytes per map entry in Go

	fmt.Printf("%-24s %14s %14s %14s %14s\n", "METHOD", "ESTIMATE", "TRUE VALUE", "ERROR %", "MEMORY")
	fmt.Println("----------------------------------------------------------------------------------------------------------")
	fmt.Printf("%-24s %14d %14d %13.2f%% %11.2f MB\n", "Exact Hash Map (est.)", TotalDatasetSeries, TotalDatasetSeries, 0.0, exactMemoryMB)
	fmt.Printf("%-24s %14d %14d %13.2f%% %11.2f KB\n", "HyperLogLog (p=14)", hllEst, TotalDatasetSeries, hllErr, float64(hll.MemoryBytes())/1024)
	fmt.Printf("HLL throughput: %.2f million series/sec (Duration: %s)\n", float64(TotalDatasetSeries)/durHLL.Seconds()/1e6, durHLL.Round(time.Millisecond))
	fmt.Println("----------------------------------------------------------------------------------------------------------")

	// Step 4: Bloom Filter FPR on 10M Capacity
	fmt.Println("\n----------------------------------------------------------------------------------------------------------")
	fmt.Println("EXPERIMENT 3: BLOOM FILTER (10,000,000 ITEMS, TARGET FPR = 1.00%)")
	fmt.Println("----------------------------------------------------------------------------------------------------------")

	bf, _ := probabilistic.NewBloomFilter(TotalDatasetSeries, 0.01)
	tBF := time.Now()
	for id := uint32(1); id <= TotalDatasetSeries; id++ {
		var b [4]byte
		b[0] = byte(id)
		b[1] = byte(id >> 8)
		b[2] = byte(id >> 16)
		b[3] = byte(id >> 24)
		bf.Add(b[:])
	}
	durBF := time.Since(tBF)

	// Test with 100,000 disjoint keys
	testDisjoint := 100_000
	falsePositives := 0
	for id := uint32(TotalDatasetSeries + 1); id <= uint32(TotalDatasetSeries+testDisjoint); id++ {
		var b [4]byte
		b[0] = byte(id)
		b[1] = byte(id >> 8)
		b[2] = byte(id >> 16)
		b[3] = byte(id >> 24)
		if bf.Contains(b[:]) {
			falsePositives++
		}
	}
	empiricalFPR := float64(falsePositives) / float64(testDisjoint) * 100

	fmt.Printf("Bloom Filter Memory:     %.2f MB (%d bits, k=%d hash functions)\n",
		float64(bf.MemoryBytes())/(1024*1024), bf.Bits(), bf.HashFunctions())
	fmt.Printf("Items Inserted:          %d (Duration: %s, %.2f M items/s)\n",
		bf.Count(), durBF.Round(time.Millisecond), float64(TotalDatasetSeries)/durBF.Seconds()/1e6)
	fmt.Printf("Theoretical FPR:         %.3f%%\n", bf.TheoreticalFPR()*100)
	fmt.Printf("Empirical FPR:           %.3f%% (%d false positives out of %d absent keys)\n",
		empiricalFPR, falsePositives, testDisjoint)
	fmt.Println("----------------------------------------------------------------------------------------------------------")

	// Step 5: Failure scenario drill (Regex expansion OOM)
	RunFailureDrill(ds)

	return nil
}
