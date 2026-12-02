package main

import (
	"fmt"
	"math/rand/v2"

	"11_inverted_index_postings_sketches/index"
)

const (
	TotalDatasetSeries = 10_000_000
)

// SyntheticDataset holds compact postings lists representing 10 million time series.
// By packing SeriesIDs into uint32 slices, 10M elements require only ~40 MB of memory.
type SyntheticDataset struct {
	TotalSeries int

	// Postings lists for skewed dimensions
	EnvProd    []index.SeriesID // 80% (8,000,000)
	EnvStaging []index.SeriesID // 15% (1,500,000)
	EnvDev     []index.SeriesID // 5%  (500,000)

	Status200 []index.SeriesID // 95% (9,500,000)
	Status500 []index.SeriesID // 4%  (400,000)
	Status503 []index.SeriesID // 1%  (100,000)

	TenantSkewed []index.SeriesID // 50% (5,000,000)
	TenantRare   []index.SeriesID // 0.001% (100 series)

	Index *index.InvertedIndex
}

// Generate10MDataset deterministically generates 10,000,000 series with realistic Zipfian skew.
func Generate10MDataset() *SyntheticDataset {
	ds := &SyntheticDataset{
		TotalSeries:  TotalDatasetSeries,
		EnvProd:      make([]index.SeriesID, 0, 8_000_000),
		EnvStaging:   make([]index.SeriesID, 0, 1_500_000),
		EnvDev:       make([]index.SeriesID, 0, 500_000),
		Status200:    make([]index.SeriesID, 0, 9_500_000),
		Status500:    make([]index.SeriesID, 0, 400_000),
		Status503:    make([]index.SeriesID, 0, 100_000),
		TenantSkewed: make([]index.SeriesID, 0, 5_000_000),
		TenantRare:   make([]index.SeriesID, 0, 100),
		Index:        index.NewInvertedIndex(),
	}

	// Pseudo-random deterministic assignment with Zipfian skew
	rng := rand.New(rand.NewPCG(42, 1337))

	for id := index.SeriesID(1); id <= TotalDatasetSeries; id++ {
		// 1. Env dimension: 80% prod, 15% staging, 5% dev
		rEnv := rng.IntN(100)
		if rEnv < 80 {
			ds.EnvProd = append(ds.EnvProd, id)
		} else if rEnv < 95 {
			ds.EnvStaging = append(ds.EnvStaging, id)
		} else {
			ds.EnvDev = append(ds.EnvDev, id)
		}

		// 2. Status dimension: 95% 200, 4% 500, 1% 503
		rStatus := rng.IntN(100)
		if rStatus < 95 {
			ds.Status200 = append(ds.Status200, id)
		} else if rStatus < 99 {
			ds.Status500 = append(ds.Status500, id)
		} else {
			ds.Status503 = append(ds.Status503, id)
		}

		// 3. Tenant dimension: 50% skewed tenant, rare tenant has exactly 100 hits
		if id%2 == 0 {
			ds.TenantSkewed = append(ds.TenantSkewed, id)
		}

		// Tenant rare appears on 100 specific IDs scattered near the tail
		if id > 9_990_000 && id%100 == 0 && len(ds.TenantRare) < 100 {
			ds.TenantRare = append(ds.TenantRare, id)
		}
	}

	// Also index a representative sample into index.InvertedIndex for matcher tests
	sampleSize := index.SeriesID(100_000)
	for id := index.SeriesID(1); id <= sampleSize; id++ {
		env := "prod"
		if id%20 == 0 {
			env = "dev"
		} else if id%5 == 0 {
			env = "staging"
		}

		status := "200"
		if id%100 == 0 {
			status = "503"
		} else if id%25 == 0 {
			status = "500"
		}

		tenant := "tenant_common"
		if id%1000 == 0 {
			tenant = "tenant_rare"
		}

		ds.Index.Add(id, index.Labels{
			{Name: "env", Value: env},
			{Name: "status", Value: status},
			{Name: "tenant", Value: tenant},
			{Name: "service", Value: fmt.Sprintf("svc_%d", id%50)},
		})
	}

	return ds
}
