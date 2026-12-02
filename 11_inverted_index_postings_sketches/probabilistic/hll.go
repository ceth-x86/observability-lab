package probabilistic

import (
	"fmt"
	"math"
	"math/bits"
)

// HyperLogLog is an algorithm for the count-distinct problem, approximating the number of
// unique elements in a multiset with a fixed memory footprint.
type HyperLogLog struct {
	p         uint8   // Precision: number of bits for register indexing (4..18)
	m         uint32  // Number of registers (2^p)
	alpha     float64 // Normalization constant alpha_m
	registers []uint8 // Array of 8-bit registers storing max leading zeros
}

// NewHyperLogLog initializes a HyperLogLog sketch with the specified precision p.
// Standard error is approximately 1.04 / sqrt(2^p).
// For p=14 (16,384 bytes), standard error is ~0.81%.
func NewHyperLogLog(precision uint8) (*HyperLogLog, error) {
	if precision < 4 || precision > 18 {
		return nil, fmt.Errorf("precision p must be between 4 and 18, got %d", precision)
	}

	m := uint32(1) << precision
	var alpha float64
	switch m {
	case 16:
		alpha = 0.673
	case 32:
		alpha = 0.697
	case 64:
		alpha = 0.709
	default:
		alpha = 0.7213 / (1.0 + 1.079/float64(m))
	}

	return &HyperLogLog{
		p:         precision,
		m:         m,
		alpha:     alpha,
		registers: make([]uint8, m),
	}, nil
}

// Add inserts a new item into the sketch.
func (hll *HyperLogLog) Add(data []byte) {
	x := hash64(data)

	// First p bits identify the register index
	idx := x >> (64 - hll.p)

	// Remaining 64-p bits are used to count leading zeros + 1
	w := x << hll.p
	lz := uint8(bits.LeadingZeros64(w)) + 1
	if w == 0 {
		lz = 64 - hll.p + 1
	}

	if lz > hll.registers[idx] {
		hll.registers[idx] = lz
	}
}

// Count returns the estimated distinct cardinality.
func (hll *HyperLogLog) Count() uint64 {
	mFloat := float64(hll.m)
	var sum float64
	zeros := 0

	for _, val := range hll.registers {
		sum += 1.0 / math.Pow(2, float64(val))
		if val == 0 {
			zeros++
		}
	}

	// Raw HyperLogLog estimate
	estimate := hll.alpha * mFloat * mFloat / sum

	// Small range correction (Linear Counting) when estimate <= 2.5 * m
	if estimate <= 2.5*mFloat {
		if zeros > 0 {
			estimate = mFloat * math.Log(mFloat/float64(zeros))
		}
	}

	return uint64(math.Round(estimate))
}

// Merge combines another HyperLogLog sketch into this one.
// Both sketches must have the same precision p.
func (hll *HyperLogLog) Merge(other *HyperLogLog) error {
	if hll.p != other.p {
		return fmt.Errorf("cannot merge HLL with precision %d into %d", other.p, hll.p)
	}

	for i := range hll.registers {
		if other.registers[i] > hll.registers[i] {
			hll.registers[i] = other.registers[i]
		}
	}
	return nil
}

// Precision returns parameter p.
func (hll *HyperLogLog) Precision() uint8 {
	return hll.p
}

// MemoryBytes returns the physical memory used by registers.
func (hll *HyperLogLog) MemoryBytes() int {
	return len(hll.registers)
}

// StandardError returns theoretical relative standard error (1.04 / sqrt(m)).
func (hll *HyperLogLog) StandardError() float64 {
	return 1.04 / math.Sqrt(float64(hll.m))
}
