package probabilistic

import (
	"fmt"
	"testing"
)

func BenchmarkExactSet_100k(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		set := make(map[string]struct{}, 100000)
		for i := 0; i < 100000; i++ {
			set[fmt.Sprintf("metric_series_%d", i)] = struct{}{}
		}
		_ = len(set)
	}
}

func BenchmarkHyperLogLog_100k(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		hll, _ := NewHyperLogLog(14)
		for i := 0; i < 100000; i++ {
			hll.Add([]byte(fmt.Sprintf("metric_series_%d", i)))
		}
		_ = hll.Count()
	}
}

func BenchmarkBloomFilter_InsertAndQuery(b *testing.B) {
	bf, _ := NewBloomFilter(100000, 0.01)
	key := []byte("http_requests_total{method=GET,status=200}")
	b.ResetTimer()
	b.ReportAllocs()
	for b.Loop() {
		bf.Add(key)
		_ = bf.Contains(key)
	}
}
