package probabilistic

import (
	"fmt"
	"math"
)

// CountMinSketch is a probabilistic sublinear space streaming algorithm for estimating
// item frequencies (heavy hitters). Estimates never underestimate (no false negatives),
// but may overestimate due to hash collisions with bounded probability.
type CountMinSketch struct {
	w     uint32     // Width (number of columns / counters per row)
	d     uint32     // Depth (number of rows / hash functions)
	seeds []uint64   // Random hash seeds
	table [][]uint32 // 2D array of counters
	total uint64     // Total accumulated count
}

// NewCountMinSketch creates an optimal Count-Min Sketch.
// epsilon controls error bound (error <= epsilon * TotalCount).
// delta controls confidence (probability of exceeding error bound <= delta).
func NewCountMinSketch(epsilon, delta float64) (*CountMinSketch, error) {
	if epsilon <= 0 || epsilon >= 1 {
		return nil, fmt.Errorf("epsilon must be in (0, 1), got %f", epsilon)
	}
	if delta <= 0 || delta >= 1 {
		return nil, fmt.Errorf("delta must be in (0, 1), got %f", delta)
	}

	// w = ceil(e / epsilon)
	w := uint32(math.Ceil(math.E / epsilon))
	if w < 16 {
		w = 16
	}

	// d = ceil(ln(1 / delta))
	d := uint32(math.Ceil(math.Log(1.0 / delta)))
	if d < 1 {
		d = 1
	}

	seeds := make([]uint64, d)
	table := make([][]uint32, d)
	for i := range d {
		seeds[i] = uint64(i)*0x9e3779b97f4a7c15 + 1337
		table[i] = make([]uint32, w)
	}

	return &CountMinSketch{
		w:     w,
		d:     d,
		seeds: seeds,
		table: table,
	}, nil
}

// Add increments the frequency counter for the given key.
func (cms *CountMinSketch) Add(key []byte, val uint32) {
	cms.total += uint64(val)
	for i := range cms.d {
		h := hash64WithSeed(key, cms.seeds[i]) % uint64(cms.w)
		cms.table[i][h] += val
	}
}

// Estimate returns the frequency estimate for key.
// It is guaranteed that TrueCount <= Estimate <= TrueCount + epsilon * TotalCount (with prob 1 - delta).
func (cms *CountMinSketch) Estimate(key []byte) uint32 {
	var minVal uint32 = math.MaxUint32
	for i := range cms.d {
		h := hash64WithSeed(key, cms.seeds[i]) % uint64(cms.w)
		v := cms.table[i][h]
		if v < minVal {
			minVal = v
		}
	}
	return minVal
}

// Total returns total accumulated item count.
func (cms *CountMinSketch) Total() uint64 {
	return cms.total
}

// MemoryBytes returns the physical memory used by sketch counters.
func (cms *CountMinSketch) MemoryBytes() int {
	return int(cms.w*cms.d) * 4
}
