package index

import (
	"container/heap"
	"slices"
)

// SeriesID uniquely identifies a time series within the index.
// Using uint32 supports up to 4.29 billion series while keeping
// posting lists compact (4 bytes per entry).
type SeriesID uint32

// Postings is an iterator over a strictly monotonically increasing sequence of SeriesIDs.
type Postings interface {
	// Next advances the iterator and returns true if an item is available.
	Next() bool

	// At returns the current SeriesID. Valid only if Next() or Seek() returned true.
	At() SeriesID

	// Seek advances the iterator to the smallest value >= target.
	// Returns true if such a value exists.
	Seek(target SeriesID) bool

	// Err returns any error encountered during iteration.
	Err() error
}

// emptyPostings represents an empty postings list.
type emptyPostings struct{}

func (emptyPostings) Next() bool            { return false }
func (emptyPostings) At() SeriesID          { return 0 }
func (emptyPostings) Seek(SeriesID) bool    { return false }
func (emptyPostings) Err() error            { return nil }

var Empty = emptyPostings{}

// ListPostings implements Postings over an in-memory slice of sorted, unique SeriesIDs.
type ListPostings struct {
	list []SeriesID
	cur  int
}

// NewListPostings creates a new ListPostings from a slice.
// If not already sorted, it sorts and deduplicates the slice.
func NewListPostings(list []SeriesID) *ListPostings {
	if !slices.IsSorted(list) {
		sorted := append([]SeriesID(nil), list...)
		slices.Sort(sorted)
		sorted = slices.Compact(sorted)
		return &ListPostings{list: sorted, cur: -1}
	}
	return &ListPostings{list: list, cur: -1}
}

func (p *ListPostings) Next() bool {
	p.cur++
	return p.cur < len(p.list)
}

func (p *ListPostings) At() SeriesID {
	if p.cur < 0 || p.cur >= len(p.list) {
		return 0
	}
	return p.list[p.cur]
}

// Seek advances using galloping (exponential) search followed by binary search.
// This provides O(log(step)) complexity instead of O(N) linear scans.
func (p *ListPostings) Seek(target SeriesID) bool {
	if p.cur < 0 {
		p.cur = 0
	}
	if p.cur >= len(p.list) {
		return false
	}
	if p.list[p.cur] >= target {
		return true
	}

	// Galloping search to find bounds
	low := p.cur
	step := 1
	high := low + step
	for high < len(p.list) && p.list[high] < target {
		low = high
		step <<= 1
		high = low + step
	}
	if high >= len(p.list) {
		high = len(p.list) - 1
	}

	// Binary search within [low, high]
	idx, found := slices.BinarySearch(p.list[low:high+1], target)
	p.cur = low + idx
	if found {
		return true
	}
	return p.cur < len(p.list)
}

func (p *ListPostings) Err() error {
	return nil
}

// Len returns the count of items in the underlying list.
func (p *ListPostings) Len() int {
	return len(p.list)
}

// Intersect returns a Postings iterator yielding the intersection of all input postings.
// It uses multi-way seeking (leapfrogging / zigzag) to skip non-matching ranges efficiently.
func Intersect(its ...Postings) Postings {
	switch len(its) {
	case 0:
		return Empty
	case 1:
		return its[0]
	}

	// Filter out empty iterators early
	valid := make([]Postings, 0, len(its))
	for _, it := range its {
		if it == Empty {
			return Empty
		}
		valid = append(valid, it)
	}

	return &intersectPostings{
		its:         valid,
		initialized: false,
	}
}

type intersectPostings struct {
	its         []Postings
	cur         SeriesID
	initialized bool
	err         error
}

func (it *intersectPostings) Next() bool {
	if it.err != nil {
		return false
	}

	if !it.initialized {
		// Advance all iterators to their first element
		for _, sub := range it.its {
			if !sub.Next() {
				it.err = sub.Err()
				return false
			}
		}
		it.initialized = true
	} else {
		// Advance the first iterator past the current matched ID
		if !it.its[0].Next() {
			it.err = it.its[0].Err()
			return false
		}
	}

	for {
		maxCandidate := it.its[0].At()
		matched := 1

		for i := 1; i < len(it.its); i++ {
			sub := it.its[i]
			if sub.At() < maxCandidate {
				if !sub.Seek(maxCandidate) {
					it.err = sub.Err()
					return false
				}
			}

			if sub.At() > maxCandidate {
				maxCandidate = sub.At()
				matched = 1
				// Seek earlier iterators forward
				for j := 0; j < i; j++ {
					if !it.its[j].Seek(maxCandidate) {
						it.err = it.its[j].Err()
						return false
					}
					if it.its[j].At() > maxCandidate {
						maxCandidate = it.its[j].At()
						// Reset matching count and restart outer check
						matched = 1
						break
					} else {
						matched++
					}
				}
			} else {
				matched++
			}
		}

		if matched == len(it.its) {
			it.cur = maxCandidate
			return true
		}
	}
}

func (it *intersectPostings) At() SeriesID {
	return it.cur
}

func (it *intersectPostings) Seek(target SeriesID) bool {
	if it.err != nil {
		return false
	}
	it.initialized = true

	// Seek all sub-iterators to target
	for _, sub := range it.its {
		if !sub.Seek(target) {
			it.err = sub.Err()
			return false
		}
	}

	// Verify if all landed on the exact same SeriesID
	maxCandidate := it.its[0].At()
	allEqual := true
	for i := 1; i < len(it.its); i++ {
		if it.its[i].At() != maxCandidate {
			allEqual = false
			break
		}
	}

	if allEqual {
		it.cur = maxCandidate
		return true
	}

	// If not all equal, advance via Next() to find the next common element
	return it.Next()
}

func (it *intersectPostings) Err() error {
	return it.err
}

// Union returns a Postings iterator yielding the unique union of all input postings.
// It employs a min-heap to merge K sorted streams in O(N log K) time.
func Union(its ...Postings) Postings {
	switch len(its) {
	case 0:
		return Empty
	case 1:
		return its[0]
	}

	h := make(postingsHeap, 0, len(its))
	for _, it := range its {
		if it != Empty && it.Next() {
			h = append(h, it)
		}
	}
	heap.Init(&h)

	return &unionPostings{
		heap: h,
	}
}

type postingsHeap []Postings

func (h postingsHeap) Len() int           { return len(h) }
func (h postingsHeap) Less(i, j int) bool { return h[i].At() < h[j].At() }
func (h postingsHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *postingsHeap) Push(x any)        { *h = append(*h, x.(Postings)) }
func (h *postingsHeap) Pop() any {
	old := *h
	n := len(old)
	x := old[n-1]
	*h = old[0 : n-1]
	return x
}

type unionPostings struct {
	heap        postingsHeap
	cur         SeriesID
	initialized bool
	err         error
}

func (u *unionPostings) Next() bool {
	if len(u.heap) == 0 {
		return false
	}

	if !u.initialized {
		u.initialized = true
		u.cur = u.heap[0].At()
		return true
	}

	prev := u.cur
	for len(u.heap) > 0 {
		top := u.heap[0]
		if top.At() == prev {
			if top.Next() {
				heap.Fix(&u.heap, 0)
			} else {
				if err := top.Err(); err != nil {
					u.err = err
					return false
				}
				heap.Pop(&u.heap)
			}
		} else {
			u.cur = top.At()
			return true
		}
	}

	return false
}

func (u *unionPostings) At() SeriesID {
	return u.cur
}

func (u *unionPostings) Seek(target SeriesID) bool {
	for len(u.heap) > 0 {
		top := u.heap[0]
		if top.At() < target {
			if top.Seek(target) {
				heap.Fix(&u.heap, 0)
			} else {
				if err := top.Err(); err != nil {
					u.err = err
					return false
				}
				heap.Pop(&u.heap)
			}
		} else {
			break
		}
	}

	if len(u.heap) == 0 {
		return false
	}
	u.initialized = true
	u.cur = u.heap[0].At()
	return true
}

func (u *unionPostings) Err() error {
	return u.err
}

// ExpandPostings consumes a Postings iterator and materializes all values into a slice.
func ExpandPostings(p Postings) ([]SeriesID, error) {
	if p == nil || p == Empty {
		return nil, nil
	}
	var res []SeriesID
	for p.Next() {
		res = append(res, p.At())
	}
	return res, p.Err()
}
