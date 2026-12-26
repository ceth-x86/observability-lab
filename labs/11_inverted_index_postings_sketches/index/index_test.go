package index

import (
	"slices"
	"testing"
)

func TestInvertedIndex_BasicLookupAndMatchers(t *testing.T) {
	idx := NewInvertedIndex()

	idx.Add(1, Labels{{"job", "api"}, {"env", "prod"}, {"status", "200"}})
	idx.Add(2, Labels{{"job", "api"}, {"env", "prod"}, {"status", "500"}})
	idx.Add(3, Labels{{"job", "worker"}, {"env", "prod"}, {"status", "200"}})
	idx.Add(4, Labels{{"job", "worker"}, {"env", "staging"}, {"status", "500"}})
	idx.Add(5, Labels{{"job", "api"}, {"env", "dev"}, {"status", "200"}})

	if idx.SeriesCount() != 5 {
		t.Fatalf("expected 5 series, got %d", idx.SeriesCount())
	}

	// 1. Equal Matcher
	m1, _ := NewMatcher(MatchEqual, "job", "api")
	res1, _ := ExpandPostings(m1.MatcherPostings(idx))
	if !slices.Equal(res1, []SeriesID{1, 2, 5}) {
		t.Fatalf("unexpected Equal match: %v", res1)
	}

	// 2. NotEqual Matcher
	m2, _ := NewMatcher(MatchNotEqual, "env", "prod")
	res2, _ := ExpandPostings(m2.MatcherPostings(idx))
	if !slices.Equal(res2, []SeriesID{4, 5}) {
		t.Fatalf("unexpected NotEqual match: %v", res2)
	}

	// 3. Regexp Matcher
	m3, _ := NewMatcher(MatchRegexp, "status", "5..")
	res3, _ := ExpandPostings(m3.MatcherPostings(idx))
	if !slices.Equal(res3, []SeriesID{2, 4}) {
		t.Fatalf("unexpected Regexp match: %v", res3)
	}

	// 4. Conjunction query: job="api" AND env="prod" AND status=~"5.."
	queryRes, _ := ExpandPostings(ExecuteQuery(idx, []Matcher{m1, {Type: MatchEqual, Name: "env", Value: "prod"}, m3}, true))
	if !slices.Equal(queryRes, []SeriesID{2}) {
		t.Fatalf("unexpected query result: %v", queryRes)
	}
}

func TestSelectivityOptimization(t *testing.T) {
	idx := NewInvertedIndex()
	// Common label (99 series)
	for i := SeriesID(1); i <= 100; i++ {
		idx.Add(i, Labels{{"env", "prod"}})
	}
	// Rare label (1 series)
	idx.Add(42, Labels{{"error_id", "rare_42"}})

	mBroad, _ := NewMatcher(MatchEqual, "env", "prod")
	mRare, _ := NewMatcher(MatchEqual, "error_id", "rare_42")

	if mBroad.EstimateCardinality(idx) <= mRare.EstimateCardinality(idx) {
		t.Fatalf("broad matcher should have larger estimated cardinality")
	}

	res, _ := ExpandPostings(ExecuteQuery(idx, []Matcher{mBroad, mRare}, true))
	if !slices.Equal(res, []SeriesID{42}) {
		t.Fatalf("expected [42], got %v", res)
	}
}
