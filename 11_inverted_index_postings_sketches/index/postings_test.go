package index

import (
	"slices"
	"testing"
)

func TestListPostings_NextAndSeek(t *testing.T) {
	data := []SeriesID{10, 20, 30, 40, 50, 60, 70, 80, 90, 100}
	p := NewListPostings(data)

	// Test Next
	if !p.Next() || p.At() != 10 {
		t.Fatalf("expected 10, got %d", p.At())
	}
	if !p.Next() || p.At() != 20 {
		t.Fatalf("expected 20, got %d", p.At())
	}

	// Test Seek forward to existing
	if !p.Seek(50) || p.At() != 50 {
		t.Fatalf("expected Seek(50) to land on 50, got %d", p.At())
	}

	// Test Seek forward to non-existing (should land on next greater)
	if !p.Seek(65) || p.At() != 70 {
		t.Fatalf("expected Seek(65) to land on 70, got %d", p.At())
	}

	// Test Seek beyond bounds
	if p.Seek(150) {
		t.Fatalf("expected Seek(150) to return false")
	}
}

func TestIntersect_BasicAndMultiWay(t *testing.T) {
	p1 := NewListPostings([]SeriesID{1, 3, 5, 7, 9, 11, 13, 15})
	p2 := NewListPostings([]SeriesID{3, 6, 9, 12, 15})
	p3 := NewListPostings([]SeriesID{9, 15, 18})

	inter := Intersect(p1, p2, p3)
	got, err := ExpandPostings(inter)
	if err != nil {
		t.Fatal(err)
	}

	want := []SeriesID{9, 15}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestIntersect_EmptyHandling(t *testing.T) {
	p1 := NewListPostings([]SeriesID{1, 2, 3})
	p2 := Empty

	inter := Intersect(p1, p2)
	got, err := ExpandPostings(inter)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("expected empty intersection, got %v", got)
	}
}

func TestUnion_MultiWayDeduplication(t *testing.T) {
	p1 := NewListPostings([]SeriesID{1, 5, 10})
	p2 := NewListPostings([]SeriesID{2, 5, 8})
	p3 := NewListPostings([]SeriesID{3, 5, 10, 12})

	u := Union(p1, p2, p3)
	got, err := ExpandPostings(u)
	if err != nil {
		t.Fatal(err)
	}

	want := []SeriesID{1, 2, 3, 5, 8, 10, 12}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestDiff_Exclusion(t *testing.T) {
	a := NewListPostings([]SeriesID{1, 2, 3, 4, 5, 6})
	b := NewListPostings([]SeriesID{2, 4, 6, 8})

	d := Diff(a, b)
	got, err := ExpandPostings(d)
	if err != nil {
		t.Fatal(err)
	}

	want := []SeriesID{1, 3, 5}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}
