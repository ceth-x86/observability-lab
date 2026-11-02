package main

import (
	"bytes"
	"fmt"
	"runtime"

	"02_metrics_registry_cardinality/registry"
)

type Measurement struct {
	ScenarioName   string
	Requests       int
	Series         int
	RetainedHeap   uint64 // HeapAlloc retained by the registry and its active series
	ScrapeAllocs   uint64 // Bytes allocated strictly during the exposition scrape
	TotalAllocs    uint64 // Total cumulative bytes allocated during ingestion and scrape
	PayloadBytes   int
}

// RetainedBytesPerSeries returns the retained heap memory per active metric series.
func (m Measurement) RetainedBytesPerSeries() float64 {
	if m.Series == 0 {
		return 0
	}
	return float64(m.RetainedHeap) / float64(m.Series)
}

// TotalAllocsPerSeries returns total scenario allocated bytes divided by series count.
func (m Measurement) TotalAllocsPerSeries() float64 {
	if m.Series == 0 {
		return 0
	}
	return float64(m.TotalAllocs) / float64(m.Series)
}

// RunScenario executes a workload simulation and records memory statistics.
func RunScenario(sc Scenario, requests int) (Measurement, error) {
	// Pre-generate label maps to avoid benchmark noise from generator string allocations
	workload := make([]registry.Labels, requests)
	for i := range requests {
		workload[i] = sc.LabelsFor(i)
	}

	runtime.GC()
	var baseStats runtime.MemStats
	runtime.ReadMemStats(&baseStats)

	reg := registry.NewRegistry()
	counter, err := reg.RegisterCounter(
		"http_requests_total",
		"Completed HTTP requests",
		sc.LabelNames...,
	)
	if err != nil {
		return Measurement{}, fmt.Errorf("register counter: %w", err)
	}

	// 1. Ingestion phase
	for i := range requests {
		series, err := counter.With(workload[i])
		if err != nil {
			return Measurement{}, fmt.Errorf("request %d: %w", i, err)
		}
		series.Inc()
	}

	// Measure retained heap for registry structures after GC
	runtime.GC()
	var postIngestStats runtime.MemStats
	runtime.ReadMemStats(&postIngestStats)
	var retainedHeap uint64
	if postIngestStats.HeapAlloc > baseStats.HeapAlloc {
		retainedHeap = postIngestStats.HeapAlloc - baseStats.HeapAlloc
	}

	// 2. Scrape exposition phase
	var preScrapeStats runtime.MemStats
	runtime.ReadMemStats(&preScrapeStats)

	var buf bytes.Buffer
	if err := reg.WriteExposition(&buf); err != nil {
		return Measurement{}, fmt.Errorf("exposition: %w", err)
	}

	var postScrapeStats runtime.MemStats
	runtime.ReadMemStats(&postScrapeStats)

	scrapeAllocs := postScrapeStats.TotalAlloc - preScrapeStats.TotalAlloc
	totalAllocs := postScrapeStats.TotalAlloc - baseStats.TotalAlloc

	return Measurement{
		ScenarioName:   sc.Name,
		Requests:       requests,
		Series:         reg.SeriesCount(),
		RetainedHeap:   retainedHeap,
		ScrapeAllocs:   scrapeAllocs,
		TotalAllocs:    totalAllocs,
		PayloadBytes:   buf.Len(),
	}, nil
}
