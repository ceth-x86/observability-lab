package main

import (
	"fmt"
	"runtime"
	"time"

	"11_inverted_index_postings_sketches/index"
)

// RunFailureDrill demonstrates the regex expansion OOM failure mode vs streaming execution.
func RunFailureDrill(ds *SyntheticDataset) {
	fmt.Println("\n==========================================================================================================")
	fmt.Println("FAILURE SCENARIO DRILL: NEAR-UNIVERSAL REGEX EXPANSION & INTERMEDIATE ALLOCATIONS")
	fmt.Println("Query: {env=\"prod\", status=~\"2..\", tenant=\"tenant_rare\"} against 10,000,000 series")
	fmt.Println("==========================================================================================================")

	// 1. Naive Materialization approach (What causes OOM):
	// The naive engine expands the broad regex `status=~"2.."` and materializes all 9.5M elements
	// into an intermediate memory slice before intersecting with the rest.
	runtime.GC()
	var memBefore runtime.MemStats
	runtime.ReadMemStats(&memBefore)

	startNaive := time.Now()
	// Simulate naive expansion materializing 9.5M slice
	intermediateBuffer := make([]index.SeriesID, len(ds.Status200))
	copy(intermediateBuffer, ds.Status200)

	var memAfterNaive runtime.MemStats
	runtime.ReadMemStats(&memAfterNaive)
	naiveElapsed := time.Since(startNaive)

	allocatedMB := float64(memAfterNaive.TotalAlloc-memBefore.TotalAlloc) / (1024 * 1024)

	fmt.Printf("[NAIVE EXECUTION (Materialized Expansion)]:\n")
	fmt.Printf("  Intermediate array size:  %d SeriesIDs\n", len(intermediateBuffer))
	fmt.Printf("  Heap memory allocated:    %.2f MB (per query!)\n", allocatedMB)
	fmt.Printf("  Expansion time:           %s\n", naiveElapsed)
	fmt.Println("  Failure analysis:         Under concurrent queries (e.g. 50 QPS), allocating 38-76 MB per request")
	fmt.Println("                            triggers acute GC thrashing and process OOM (Out Of Memory).")

	// Free buffer for clean measurement
	intermediateBuffer = nil
	runtime.GC()

	// 2. Optimized Streaming Selectivity-Ordered Intersection:
	// The query planner reorders matchers: driving iterator is tenant_rare (100 items),
	// leapfrogging into status and env via Seek(). Zero intermediate slice allocations!
	startOpt := time.Now()
	var memBeforeOpt runtime.MemStats
	runtime.ReadMemStats(&memBeforeOpt)

	pRare := index.NewListPostings(ds.TenantRare)
	pStatus := index.NewListPostings(ds.Status200)
	pEnv := index.NewListPostings(ds.EnvProd)

	// Intersect driven by the most selective postings list
	streamingQuery := index.Intersect(pRare, pStatus, pEnv)
	matched, err := index.ExpandPostings(streamingQuery)
	if err != nil {
		fmt.Printf("error: %v\n", err)
	}

	optElapsed := time.Since(startOpt)
	var memAfterOpt runtime.MemStats
	runtime.ReadMemStats(&memAfterOpt)
	optAllocatedKB := float64(memAfterOpt.TotalAlloc-memBeforeOpt.TotalAlloc) / 1024

	fmt.Printf("\n[OPTIMIZED SELECTIVITY-ORDERED STREAMING]:\n")
	fmt.Printf("  Driving postings list:    tenant_rare (%d series)\n", len(ds.TenantRare))
	fmt.Printf("  Matched series count:     %d\n", len(matched))
	fmt.Printf("  Heap memory allocated:    %.2f KB (O(1) intermediate buffer)\n", optAllocatedKB)
	fmt.Printf("  Query execution time:     %s\n", optElapsed)
	fmt.Println("  Engineering takeaway:     Reordering predicates by selectivity (smallest posting list first)")
	fmt.Println("                            and using streaming cursor.Seek() prevents runaway memory expansion.")
	fmt.Println("==========================================================================================================")
}
