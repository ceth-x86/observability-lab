package main

import (
	"slices"
	"testing"

	"11_inverted_index_postings_sketches/index"
)

func TestPostingsOrderProducesIdenticalResults(t *testing.T) {
	ds := Generate10MDataset()

	// Order A (Naive)
	qA := index.Intersect(
		index.NewListPostings(ds.EnvProd),
		index.NewListPostings(ds.Status503),
		index.NewListPostings(ds.TenantRare),
	)
	resA, errA := index.ExpandPostings(qA)
	if errA != nil {
		t.Fatal(errA)
	}

	// Order B (Selectivity-Ordered)
	qB := index.Intersect(
		index.NewListPostings(ds.TenantRare),
		index.NewListPostings(ds.Status503),
		index.NewListPostings(ds.EnvProd),
	)
	resB, errB := index.ExpandPostings(qB)
	if errB != nil {
		t.Fatal(errB)
	}

	if !slices.Equal(resA, resB) {
		t.Fatalf("results must be identical regardless of order: got len(A)=%d, len(B)=%d", len(resA), len(resB))
	}
}
