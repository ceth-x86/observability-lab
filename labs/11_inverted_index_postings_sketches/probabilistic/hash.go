package probabilistic

// hash64 computes a 64-bit hash using a fast Fowler-Noll-Vo (FNV-1a) variant
// mixed with a finalizer avalanche step for strong bit diffusion.
func hash64(data []byte) uint64 {
	var h uint64 = 14695981039346656037
	for _, b := range data {
		h ^= uint64(b)
		h *= 1099511628211
	}
	// SplitMix64 avalanche mixer
	h ^= h >> 30
	h *= 0xbf58476d1ce4e5b9
	h ^= h >> 27
	h *= 0x94d049bb133111eb
	h ^= h >> 31
	return h
}

// hash64WithSeed computes hash64 with an initial seed.
func hash64WithSeed(data []byte, seed uint64) uint64 {
	h := seed ^ 14695981039346656037
	for _, b := range data {
		h ^= uint64(b)
		h *= 1099511628211
	}
	h ^= h >> 30
	h *= 0xbf58476d1ce4e5b9
	h ^= h >> 27
	h *= 0x94d049bb133111eb
	h ^= h >> 31
	return h
}
