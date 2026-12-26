package index

import (
	"fmt"
	"regexp"
	"slices"
)

// MatchType defines how a label is compared against series.
type MatchType int

const (
	MatchEqual MatchType = iota
	MatchNotEqual
	MatchRegexp
	MatchNotRegexp
)

func (m MatchType) String() string {
	switch m {
	case MatchEqual:
		return "="
	case MatchNotEqual:
		return "!="
	case MatchRegexp:
		return "=~"
	case MatchNotRegexp:
		return "!~"
	default:
		return "?"
	}
}

// Matcher encapsulates a single label predicate (e.g. `env="prod"` or `status=~"5.."`).
type Matcher struct {
	Type  MatchType
	Name  string
	Value string
	re    *regexp.Regexp
}

// NewMatcher creates and validates a Matcher.
func NewMatcher(t MatchType, name, value string) (Matcher, error) {
	m := Matcher{
		Type:  t,
		Name:  name,
		Value: value,
	}

	if t == MatchRegexp || t == MatchNotRegexp {
		re, err := regexp.Compile("^(?:" + value + ")$")
		if err != nil {
			return m, fmt.Errorf("invalid regexp %q: %w", value, err)
		}
		m.re = re
	}

	return m, nil
}

// Matches returns true if the candidate value satisfies the matcher predicate.
func (m Matcher) Matches(candidate string) bool {
	switch m.Type {
	case MatchEqual:
		return candidate == m.Value
	case MatchNotEqual:
		return candidate != m.Value
	case MatchRegexp:
		return m.re.MatchString(candidate)
	case MatchNotRegexp:
		return !m.re.MatchString(candidate)
	default:
		return false
	}
}

// MatcherPostings retrieves the Postings iterator matching this predicate from the index.
func (m Matcher) MatcherPostings(idx *InvertedIndex) Postings {
	switch m.Type {
	case MatchEqual:
		return idx.Postings(m.Name, m.Value)

	case MatchNotEqual:
		all := idx.All()
		matched := idx.Postings(m.Name, m.Value)
		return Diff(all, matched)

	case MatchRegexp:
		vals := idx.LabelValues(m.Name)
		var matches []Postings
		for _, v := range vals {
			if m.Matches(v) {
				p := idx.Postings(m.Name, v)
				if p != Empty {
					matches = append(matches, p)
				}
			}
		}
		return Union(matches...)

	case MatchNotRegexp:
		vals := idx.LabelValues(m.Name)
		var negatedMatches []Postings
		for _, v := range vals {
			if m.Matches(v) {
				p := idx.Postings(m.Name, v)
				if p != Empty {
					negatedMatches = append(negatedMatches, p)
				}
			}
		}
		return Diff(idx.All(), Union(negatedMatches...))

	default:
		return Empty
	}
}

// EstimateCardinality provides an estimated upper bound of series matching this predicate.
// Used by the query planner to sort posting intersections by selectivity.
func (m Matcher) EstimateCardinality(idx *InvertedIndex) int {
	total := idx.SeriesCount()
	switch m.Type {
	case MatchEqual:
		return idx.PostingsCount(m.Name, m.Value)
	case MatchNotEqual:
		c := idx.PostingsCount(m.Name, m.Value)
		return total - c
	case MatchRegexp:
		sum := 0
		for _, v := range idx.LabelValues(m.Name) {
			if m.Matches(v) {
				sum += idx.PostingsCount(m.Name, v)
			}
		}
		return sum
	case MatchNotRegexp:
		sum := 0
		for _, v := range idx.LabelValues(m.Name) {
			if m.Matches(v) {
				sum += idx.PostingsCount(m.Name, v)
			}
		}
		return total - sum
	default:
		return total
	}
}

// Diff returns an iterator over elements present in `a` but not in `b`.
func Diff(a, b Postings) Postings {
	if a == nil || a == Empty {
		return Empty
	}
	if b == nil || b == Empty {
		return a
	}
	return &diffPostings{a: a, b: b}
}

type diffPostings struct {
	a, b        Postings
	cur         SeriesID
	initialized bool
	bAdv        bool
}

func (d *diffPostings) Next() bool {
	if !d.initialized {
		d.initialized = true
		if !d.b.Next() {
			d.b = Empty
		}
	}

	for d.a.Next() {
		candidate := d.a.At()
		if d.b == Empty {
			d.cur = candidate
			return true
		}

		if d.b.At() < candidate {
			if !d.b.Seek(candidate) {
				d.b = Empty
				d.cur = candidate
				return true
			}
		}

		if d.b.At() == candidate {
			continue
		}

		d.cur = candidate
		return true
	}
	return false
}

func (d *diffPostings) At() SeriesID {
	return d.cur
}

func (d *diffPostings) Seek(target SeriesID) bool {
	if !d.a.Seek(target) {
		return false
	}
	if d.b == Empty {
		d.cur = d.a.At()
		return true
	}
	if d.b.At() < d.a.At() {
		d.b.Seek(d.a.At())
	}
	if d.b.At() == d.a.At() {
		return d.Next()
	}
	d.cur = d.a.At()
	return true
}

func (d *diffPostings) Err() error {
	if d.a != nil && d.a.Err() != nil {
		return d.a.Err()
	}
	if d.b != nil && d.b.Err() != nil {
		return d.b.Err()
	}
	return nil
}

// ExecuteQuery executes a conjunction of matchers (m1 AND m2 AND ... AND mn).
// If optimizeSelectivity is true, matchers are sorted by estimated cardinality ascending
// so that the most selective postings list serves as the driving iterator.
func ExecuteQuery(idx *InvertedIndex, matchers []Matcher, optimizeSelectivity bool) Postings {
	if len(matchers) == 0 {
		return idx.All()
	}

	ordered := append([]Matcher(nil), matchers...)
	if optimizeSelectivity {
		slices.SortFunc(ordered, func(a, b Matcher) int {
			ca := a.EstimateCardinality(idx)
			cb := b.EstimateCardinality(idx)
			if ca < cb {
				return -1
			}
			if ca > cb {
				return 1
			}
			return 0
		})
	}

	postings := make([]Postings, len(ordered))
	for i, m := range ordered {
		postings[i] = m.MatcherPostings(idx)
	}

	return Intersect(postings...)
}
