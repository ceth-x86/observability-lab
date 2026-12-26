package probabilistic

import (
	"fmt"
	"math"
)

// BloomFilter is a space-efficient probabilistic data structure used to test set membership.
// False positive matches are possible, but false negatives are impossible.
type BloomFilter struct {
	m     uint64   // Number of bits in the filter
	k     uint32   // Number of hash functions
	bits  []uint64 // Bit array packed as 64-bit words
	count uint64   // Number of elements added
}

// NewBloomFilter creates an optimal Bloom Filter for the expected item capacity and target FPR.
func NewBloomFilter(expectedElements uint64, targetFPR float64) (*BloomFilter, error) {
	if expectedElements == 0 {
		return nil, fmt.Errorf("expectedElements must be > 0")
	}
	if targetFPR <= 0 || targetFPR >= 1 {
		return nil, fmt.Errorf("targetFPR must be between 0 and 1, got %f", targetFPR)
	}

	// m = - (n * ln(p)) / (ln(2)^2)
	ln2 := math.Ln2
	mFloat := -float64(expectedElements) * math.Log(targetFPR) / (ln2 * ln2)
	m := uint64(math.Ceil(mFloat))
	if m < 64 {
		m = 64
	}

	// k = (m / n) * ln(2)
	kFloat := (float64(m) / float64(expectedElements)) * ln2
	k := uint32(math.Round(kFloat))
	if k < 1 {
		k = 1
	}

	words := (m + 63) / 64
	return &BloomFilter{
		m:    m,
		k:    k,
		bits: make([]uint64, words),
	}, nil
}

// Add inserts an element into the Bloom Filter.
func (bf *BloomFilter) Add(data []byte) {
	h := hash64(data)
	h1 := uint32(h)
	h2 := uint32(h >> 32)
	if h2 == 0 {
		h2 = 1
	}

	// Kirsch-Mitzenmacher optimization: g_i(x) = h1 + i * h2
	for i := uint32(0); i < bf.k; i++ {
		pos := (uint64(h1) + uint64(i)*uint64(h2)) % bf.m
		bf.bits[pos/64] |= 1 << (pos % 64)
	}
	bf.count++
}

// Contains tests if an element might be in the set.
// If it returns false, the element is definitely not in the set.
// If it returns true, the element is likely in the set with error probability <= targetFPR.
func (bf *BloomFilter) Contains(data []byte) bool {
	h := hash64(data)
	h1 := uint32(h)
	h2 := uint32(h >> 32)
	if h2 == 0 {
		h2 = 1
	}

	for i := uint32(0); i < bf.k; i++ {
		pos := (uint64(h1) + uint64(i)*uint64(h2)) % bf.m
		if (bf.bits[pos/64] & (1 << (pos % 64))) == 0 {
			return false
		}
	}
	return true
}

// Bits returns total bit capacity.
func (bf *BloomFilter) Bits() uint64 {
	return bf.m
}

// HashFunctions returns the number of hash functions k.
func (bf *BloomFilter) HashFunctions() uint32 {
	return bf.k
}

// Count returns the number of inserted elements.
func (bf *BloomFilter) Count() uint64 {
	return bf.count
}

// TheoreticalFPR calculates the current false-positive rate based on items added:
// p ≈ (1 - e^(-k * n / m))^k
func (bf *BloomFilter) TheoreticalFPR() float64 {
	if bf.count == 0 {
		return 0
	}
	exponent := -float64(bf.k) * float64(bf.count) / float64(bf.m)
	return math.Pow(1-math.Exp(exponent), float64(bf.k))
}

// MemoryBytes returns the physical memory footprint of the bit array.
func (bf *BloomFilter) MemoryBytes() int {
	return len(bf.bits) * 8
}
