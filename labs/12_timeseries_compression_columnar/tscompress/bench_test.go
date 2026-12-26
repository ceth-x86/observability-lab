package tscompress_test

import (
	"math/rand"
	"testing"

	"12_timeseries_compression_columnar/lab"
	"12_timeseries_compression_columnar/tscompress"
)

const benchPoints = 10_000
const benchBlockSize = 1024

func BenchmarkDoDTimestamps(b *testing.B) {
	ds := lab.GenerateSmoothCounters(benchPoints, 42)
	b.Run("Encode", func(b *testing.B) {
		b.ReportAllocs()
		b.SetBytes(int64(len(ds.Timestamps) * 8))
		for i := 0; i < b.N; i++ {
			if _, _, err := tscompress.EncodeTimestampBlock(ds.Timestamps); err != nil {
				b.Fatal(err)
			}
		}
	})

	blk, _, err := tscompress.EncodeTimestampBlock(ds.Timestamps)
	if err != nil {
		b.Fatal(err)
	}
	b.Run("StreamDecode", func(b *testing.B) {
		b.ReportAllocs()
		b.SetBytes(int64(len(ds.Timestamps) * 8))
		for i := 0; i < b.N; i++ {
			it, err := tscompress.NewTimestampIterator(blk)
			if err != nil {
				b.Fatal(err)
			}
			var sink int64
			for it.Next() {
				sink ^= it.Value()
			}
			if it.Err() != nil {
				b.Fatal(it.Err())
			}
			_ = sink
		}
	})
}

func BenchmarkGorillaXOR(b *testing.B) {
	datasets := []lab.Dataset{
		lab.GenerateSmoothCounters(benchPoints, 42),
		lab.GenerateNoisyGauges(benchPoints, 43),
		lab.GenerateLatencySeries(benchPoints, 46),
	}

	for _, ds := range datasets {
		b.Run(ds.Name+"/Encode", func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(len(ds.Values) * 8))
			for i := 0; i < b.N; i++ {
				if _, _, err := tscompress.EncodeFloatBlock(ds.Values, ds.Timestamps[0], ds.Timestamps[len(ds.Timestamps)-1]); err != nil {
					b.Fatal(err)
				}
			}
		})

		blk, _, err := tscompress.EncodeFloatBlock(ds.Values, ds.Timestamps[0], ds.Timestamps[len(ds.Timestamps)-1])
		if err != nil {
			b.Fatal(err)
		}
		b.Run(ds.Name+"/StreamDecode", func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(len(ds.Values) * 8))
			for i := 0; i < b.N; i++ {
				it, err := tscompress.NewFloatIterator(blk)
				if err != nil {
					b.Fatal(err)
				}
				var sink float64
				for it.Next() {
					sink += it.Value()
				}
				if it.Err() != nil {
					b.Fatal(it.Err())
				}
				_ = sink
			}
		})
	}
}

func BenchmarkColumnCodecs(b *testing.B) {
	dsConst := lab.GenerateConstants(benchPoints, 45)
	dsCounter := lab.GenerateSmoothCounters(benchPoints, 42)

	b.Run("DeltaZigZagInt64/Encode", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			_ = tscompress.EncodeInt64DeltaBlock(dsCounter.IntValues, 0, benchPoints)
		}
	})
	deltaBlk := tscompress.EncodeInt64DeltaBlock(dsCounter.IntValues, 0, benchPoints)
	b.Run("DeltaZigZagInt64/StreamDecode", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			it, err := tscompress.NewInt64Iterator(deltaBlk)
			if err != nil {
				b.Fatal(err)
			}
			for it.Next() {
				_ = it.Value()
			}
			if it.Err() != nil {
				b.Fatal(it.Err())
			}
		}
	})

	b.Run("RLEInt64/Encode", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			_ = tscompress.EncodeInt64RLEBlock(dsConst.IntValues, 0, benchPoints)
		}
	})
	rleBlk := tscompress.EncodeInt64RLEBlock(dsConst.IntValues, 0, benchPoints)
	b.Run("RLEInt64/StreamDecode", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			it, err := tscompress.NewInt64Iterator(rleBlk)
			if err != nil {
				b.Fatal(err)
			}
			for it.Next() {
				_ = it.Value()
			}
			if it.Err() != nil {
				b.Fatal(it.Err())
			}
		}
	})

	b.Run("DictRLEString/Encode", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			_ = tscompress.EncodeStringDictRLEBlock(dsConst.Labels, 0, benchPoints)
		}
	})
	dictBlk := tscompress.EncodeStringDictRLEBlock(dsConst.Labels, 0, benchPoints)
	b.Run("DictRLEString/StreamDecode", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			it, err := tscompress.NewStringIterator(dictBlk)
			if err != nil {
				b.Fatal(err)
			}
			for it.Next() {
				_ = it.Value()
			}
			if it.Err() != nil {
				b.Fatal(it.Err())
			}
		}
	})
}

func BenchmarkSeekGranularity(b *testing.B) {
	ds := lab.GenerateSmoothCounters(100_000, 42)
	rng := rand.New(rand.NewSource(123))
	targets := make([]int64, 4096)
	for i := range targets {
		targets[i] = ds.Timestamps[rng.Intn(len(ds.Timestamps))]
	}

	for _, bs := range []int{128, 1024, 8192} {
		blocks, _, _, err := tscompress.EncodeSeriesBlocks(ds.Timestamps, ds.Values, bs)
		if err != nil {
			b.Fatal(err)
		}
		sr, err := tscompress.NewSeriesReader(blocks)
		if err != nil {
			b.Fatal(err)
		}

		name := "Block128"
		if bs == 1024 {
			name = "Block1024"
		} else if bs == 8192 {
			name = "Block8192"
		}

		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			totalDecoded := 0
			for i := 0; i < b.N; i++ {
				if !sr.Seek(targets[i%len(targets)]) {
					b.Fatalf("seek failed: %v", sr.Err())
				}
				totalDecoded += sr.LastSeekDecoded()
			}
			b.ReportMetric(float64(totalDecoded)/float64(b.N), "pts-decoded/op")
		})
	}
}
