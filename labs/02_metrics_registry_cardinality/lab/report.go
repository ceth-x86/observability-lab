package main

import (
	"fmt"
)

// PrintReport outputs a formatted comparison table with distinct retained heap and scrape cost metrics.
func PrintReport(measurements []Measurement) {
	fmt.Println("=====================================================================================================================")
	fmt.Println("LAB 02: HIGH-CARDINALITY BLAST RADIUS & MEMORY BENCHMARK (10,000 REQUESTS)")
	fmt.Println("=====================================================================================================================")
	fmt.Printf("%-24s %8s %8s %14s %14s %14s %14s %14s\n",
		"SCENARIO",
		"REQUESTS",
		"SERIES",
		"RETAINED_HEAP",
		"HEAP/SERIES",
		"SCRAPE_ALLOCS",
		"PAYLOAD",
		"TOTAL_ALLOCS",
	)
	fmt.Println("---------------------------------------------------------------------------------------------------------------------")

	for _, m := range measurements {
		fmt.Printf("%-24s %8d %8d %14s %14.1f %14s %14s %14s\n",
			m.ScenarioName,
			m.Requests,
			m.Series,
			formatBytes(m.RetainedHeap),
			m.RetainedBytesPerSeries(),
			formatBytes(m.ScrapeAllocs),
			formatBytes(uint64(m.PayloadBytes)),
			formatBytes(m.TotalAllocs),
		)
	}

	fmt.Println("=====================================================================================================================")
	fmt.Println("Engineering Takeaways:")
	fmt.Println("1. Under bounded_route, 10,000 requests map to exactly 200 series, retaining only minimal long-lived heap memory.")
	fmt.Println("2. Injecting raw_path or user_id retains megabytes of live series structures and label maps in the Go heap.")
	fmt.Println("3. Scrape allocations (SCRAPE_ALLOCS) scale linearly with active series count, putting heavy GC pressure during scrapes.")
	fmt.Println("4. PAYLOAD size grows to ~1 MB per process. Across 20 pods, scrapers must transfer and parse 20 MB on every interval.")
	fmt.Println("=====================================================================================================================")
}

func formatBytes(bytes uint64) string {
	const (
		kb = 1024
		mb = 1024 * kb
	)
	switch {
	case bytes >= mb:
		return fmt.Sprintf("%.2f MB", float64(bytes)/float64(mb))
	case bytes >= kb:
		return fmt.Sprintf("%.1f KB", float64(bytes)/float64(kb))
	default:
		return fmt.Sprintf("%d B", bytes)
	}
}
