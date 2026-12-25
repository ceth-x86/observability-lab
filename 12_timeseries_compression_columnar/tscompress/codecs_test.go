package tscompress

import (
	"math"
	"math/rand"
	"testing"
)

func TestDoDTimestampsRoundTrip(t *testing.T) {
	cases := []struct {
		name string
		ts   []int64
	}{
		{"empty", nil},
		{"single", []int64{1700000000000}},
		{"two_points", []int64{1700000000000, 1700000015000}},
		{"constant", []int64{42, 42, 42, 42, 42, 42}},
		{"regular_15s", []int64{1000, 16000, 31000, 46000, 61000, 76000}},
		{"negative_deltas", []int64{1000, 900, 800, 500, 500, 1200, -500, -10000}},
		{"all_dod_buckets", []int64{
			0,
			100,     // d1 = 100
			200,     // dod = 0
			8492,    // d = 8292, dod = +8192 (14-bit max)
			8593,    // d = 101, dod = -8191 (14-bit min)
			74230,   // d = 65637, dod = +65536 (17-bit max)
			74332,   // d = 102, dod = -65535 (17-bit min)
			598722,  // d = 524390, dod = +524288 (20-bit max)
			598825,  // d = 103, dod = -524287 (20-bit min)
			1123217, // d = 524392, dod = +524289 (64-bit fallback)
		}},
		{"min_max_int64", []int64{
			math.MinInt64,
			math.MaxInt64,
			math.MinInt64,
			0,
			math.MaxInt64,
			math.MinInt64 + 1,
			math.MaxInt64 - 1,
		}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			payload, _, err := EncodeDoDTimestamps(tc.ts)
			if err != nil {
				t.Fatalf("EncodeDoDTimestamps: %v", err)
			}
			got, err := DecodeDoDTimestamps(payload, uint32(len(tc.ts)))
			if err != nil {
				t.Fatalf("DecodeDoDTimestamps: %v", err)
			}
			if len(got) != len(tc.ts) {
				t.Fatalf("len mismatch: got %d, want %d", len(got), len(tc.ts))
			}
			for i := range tc.ts {
				if got[i] != tc.ts[i] {
					t.Fatalf("idx %d: got %d, want %d", i, got[i], tc.ts[i])
				}
			}

			// Also verify framed block + streaming iterator.
			blk, _, err := EncodeTimestampBlock(tc.ts)
			if err != nil {
				t.Fatalf("EncodeTimestampBlock: %v", err)
			}
			it, err := NewTimestampIterator(blk)
			if err != nil {
				t.Fatalf("NewTimestampIterator: %v", err)
			}
			var streamed []int64
			for it.Next() {
				streamed = append(streamed, it.Value())
			}
			if it.Err() != nil {
				t.Fatalf("TimestampIterator.Err: %v", it.Err())
			}
			if len(streamed) != len(tc.ts) {
				t.Fatalf("streamed len=%d, want %d", len(streamed), len(tc.ts))
			}
			for i := range tc.ts {
				if streamed[i] != tc.ts[i] {
					t.Fatalf("streamed[%d]=%d, want %d", i, streamed[i], tc.ts[i])
				}
			}
		})
	}
}

// TestDoDBucketBoundaries pins the bucket chosen at each edge, which a round trip alone cannot show.
func TestDoDBucketBoundaries(t *testing.T) {
	const header = 128 // first timestamp + first delta
	cases := []struct {
		dod  int64
		bits int
	}{
		{0, 1},
		{-8191, 16}, {8192, 16},
		{-8192, 20}, {8193, 20}, {-65535, 20}, {65536, 20},
		{-65536, 24}, {65537, 24}, {-524287, 24}, {524288, 24},
		{-524288, 68}, {524289, 68},
	}
	for _, tc := range cases {
		ts := []int64{0, 15_000, 30_000 + tc.dod}
		_, stats, err := EncodeDoDTimestamps(ts)
		if err != nil {
			t.Fatalf("dod %d: %v", tc.dod, err)
		}
		if got := stats.TotalBits - header; got != tc.bits {
			t.Errorf("dod %d: got %d bits, want %d", tc.dod, got, tc.bits)
		}
	}
}

func TestGorillaXORRoundTripBitExact(t *testing.T) {
	negZero := math.Copysign(0, -1)
	customNaN1 := math.Float64frombits(0x7ff8000000001234)
	customNaN2 := math.Float64frombits(0xfff800000000abcd)
	rng := rand.New(rand.NewSource(99))
	randomFloats := make([]float64, 512)
	for i := range randomFloats {
		randomFloats[i] = math.Float64frombits(rng.Uint64())
	}

	cases := []struct {
		name string
		vals []float64
	}{
		{"empty", nil},
		{"single", []float64{3.141592653589793}},
		{"constant", []float64{42.0, 42.0, 42.0, 42.0, 42.0}},
		{"special_ieee754", []float64{
			0.0,
			negZero,
			0.0,
			negZero,
			math.Inf(1),
			math.Inf(-1),
			math.NaN(),
			customNaN1,
			customNaN2,
			math.SmallestNonzeroFloat64,
			-math.SmallestNonzeroFloat64,
			math.MaxFloat64,
			-math.MaxFloat64,
			1.0,
			1.0 + math.SmallestNonzeroFloat64,
		}},
		{"full_random_bits", randomFloats},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			payload, _, err := EncodeGorillaXOR(tc.vals)
			if err != nil {
				t.Fatalf("EncodeGorillaXOR: %v", err)
			}
			got, err := DecodeGorillaXOR(payload, uint32(len(tc.vals)))
			if err != nil {
				t.Fatalf("DecodeGorillaXOR: %v", err)
			}
			if len(got) != len(tc.vals) {
				t.Fatalf("len=%d, want %d", len(got), len(tc.vals))
			}
			for i := range tc.vals {
				if math.Float64bits(got[i]) != math.Float64bits(tc.vals[i]) {
					t.Fatalf("idx %d: bits 0x%016x != want 0x%016x", i, math.Float64bits(got[i]), math.Float64bits(tc.vals[i]))
				}
			}

			// Framed block + streaming FloatIterator.
			blk, _, err := EncodeFloatBlock(tc.vals, 0, int64(len(tc.vals)))
			if err != nil {
				t.Fatalf("EncodeFloatBlock: %v", err)
			}
			it, err := NewFloatIterator(blk)
			if err != nil {
				t.Fatalf("NewFloatIterator: %v", err)
			}
			var streamed []float64
			for it.Next() {
				streamed = append(streamed, it.Value())
			}
			if it.Err() != nil {
				t.Fatalf("FloatIterator.Err: %v", it.Err())
			}
			if len(streamed) != len(tc.vals) {
				t.Fatalf("streamed len=%d, want %d", len(streamed), len(tc.vals))
			}
			for i := range tc.vals {
				if math.Float64bits(streamed[i]) != math.Float64bits(tc.vals[i]) {
					t.Fatalf("streamed idx %d: bits 0x%016x != want 0x%016x", i, math.Float64bits(streamed[i]), math.Float64bits(tc.vals[i]))
				}
			}
		})
	}
}

func TestVarintAndZigZagRoundTrip(t *testing.T) {
	u64s := []uint64{
		0, 1, 127, 128, 129, 16383, 16384,
		(1 << 21) - 1, 1 << 21,
		math.MaxUint32, math.MaxUint32 + 1,
		(1 << 63) - 1, 1 << 63, math.MaxUint64 - 1, math.MaxUint64,
	}
	blkU := EncodeUint64Block(u64s, 0, 100)
	itU, err := NewUint64Iterator(blkU)
	if err != nil {
		t.Fatalf("NewUint64Iterator: %v", err)
	}
	var gotU []uint64
	for itU.Next() {
		gotU = append(gotU, itU.Value())
	}
	if itU.Err() != nil {
		t.Fatalf("Uint64Iterator.Err: %v", itU.Err())
	}
	if len(gotU) != len(u64s) {
		t.Fatalf("gotU len=%d, want %d", len(gotU), len(u64s))
	}
	for i := range u64s {
		if gotU[i] != u64s[i] {
			t.Fatalf("u64[%d]=%d, want %d", i, gotU[i], u64s[i])
		}
	}

	// Verify ZigZag bijection on edge signed values.
	i64s := []int64{
		0, -1, 1, -2, 2, -64, 64, -128, 127,
		math.MinInt32, math.MaxInt32,
		math.MinInt64, math.MinInt64 + 1, math.MaxInt64 - 1, math.MaxInt64,
	}
	for _, v := range i64s {
		if got := ZigZagDecode(ZigZagEncode(v)); got != v {
			t.Fatalf("ZigZag(%d) -> %d", v, got)
		}
	}

	// Empty, single, and full edge slice for VarintZigZag & DeltaZigZag.
	for _, slice := range [][]int64{nil, {math.MinInt64}, i64s} {
		for _, enc := range []struct {
			name string
			fn   func([]int64, int64, int64) []byte
		}{
			{"varint_zigzag", EncodeInt64VarintBlock},
			{"delta_zigzag", EncodeInt64DeltaBlock},
		} {
			blk := enc.fn(slice, 0, 1)
			it, err := NewInt64Iterator(blk)
			if err != nil {
				t.Fatalf("%s NewInt64Iterator: %v", enc.name, err)
			}
			var got []int64
			for it.Next() {
				got = append(got, it.Value())
			}
			if it.Err() != nil {
				t.Fatalf("%s Err: %v", enc.name, it.Err())
			}
			if len(got) != len(slice) {
				t.Fatalf("%s len=%d, want %d", enc.name, len(got), len(slice))
			}
			for i := range slice {
				if got[i] != slice[i] {
					t.Fatalf("%s[%d]=%d, want %d", enc.name, i, got[i], slice[i])
				}
			}
		}
	}
}

func TestRLEAndDictionaryRoundTrip(t *testing.T) {
	// Long run of int64 values including MinInt64/MaxInt64.
	longInts := make([]int64, 0, 10005)
	for i := 0; i < 5000; i++ {
		longInts = append(longInts, 42)
	}
	longInts = append(longInts, math.MinInt64, math.MaxInt64, math.MaxInt64)
	for i := 0; i < 5002; i++ {
		longInts = append(longInts, -7)
	}

	for _, tc := range [][]int64{nil, {0}, {1, 2, 3}, longInts} {
		raw := EncodeRLEInt64(tc)
		got, err := DecodeRLEInt64(raw, uint32(len(tc)))
		if err != nil {
			t.Fatalf("DecodeRLEInt64 len=%d: %v", len(tc), err)
		}
		if len(got) != len(tc) {
			t.Fatalf("DecodeRLEInt64 len=%d, want %d", len(got), len(tc))
		}
		for i := range tc {
			if got[i] != tc[i] {
				t.Fatalf("RLEInt64[%d]=%d, want %d", i, got[i], tc[i])
			}
		}

		blk := EncodeInt64RLEBlock(tc, 0, 10)
		it, err := NewInt64Iterator(blk)
		if err != nil {
			t.Fatalf("NewInt64Iterator(RLE): %v", err)
		}
		var streamed []int64
		for it.Next() {
			streamed = append(streamed, it.Value())
		}
		if it.Err() != nil {
			t.Fatalf("Int64Iterator(RLE).Err: %v", it.Err())
		}
		if len(streamed) != len(tc) {
			t.Fatalf("streamed RLE int64 len=%d, want %d", len(streamed), len(tc))
		}
	}

	// Strings: empty, single, empty-string values, unicode, long runs, repeated low-cardinality labels.
	longStrings := make([]string, 0, 6000)
	labels := []string{"prod", "us-east-1", "200", "", "日本語-metric"}
	for i := 0; i < 6000; i++ {
		longStrings = append(longStrings, labels[(i/200)%len(labels)])
	}

	strCases := [][]string{
		nil,
		{""},
		{"only-one"},
		{"a", "b", "c", "a", "b", "c"},
		longStrings,
	}
	for _, sc := range strCases {
		for _, codec := range []struct {
			name   string
			encode func([]string, int64, int64) []byte
		}{
			{"rle", EncodeStringRLEBlock},
			{"dict", EncodeStringDictBlock},
			{"dict_rle", EncodeStringDictRLEBlock},
		} {
			blk := codec.encode(sc, 0, 100)
			it, err := NewStringIterator(blk)
			if err != nil {
				t.Fatalf("%s NewStringIterator: %v", codec.name, err)
			}
			var got []string
			for it.Next() {
				got = append(got, it.Value())
			}
			if it.Err() != nil {
				t.Fatalf("%s Err: %v", codec.name, it.Err())
			}
			if len(got) != len(sc) {
				t.Fatalf("%s len=%d, want %d", codec.name, len(got), len(sc))
			}
			for i := range sc {
				if got[i] != sc[i] {
					t.Fatalf("%s[%d]=%q, want %q", codec.name, i, got[i], sc[i])
				}
			}
		}
	}
}

func TestSeekBehaviorSingleAndMultiBlock(t *testing.T) {
	const n = 2500
	ts := make([]int64, n)
	vals := make([]float64, n)
	for i := 0; i < n; i++ {
		ts[i] = 1_700_000_000_000 + int64(i)*15_000
		vals[i] = float64(i) * 0.5
	}

	// 1. Single-block TimestampIterator.Seek
	tsBlk, _, err := EncodeTimestampBlock(ts[:100])
	if err != nil {
		t.Fatalf("EncodeTimestampBlock: %v", err)
	}
	tit, err := NewTimestampIterator(tsBlk)
	if err != nil {
		t.Fatalf("NewTimestampIterator: %v", err)
	}
	// Past MaxTS -> fast skip with 0 points decoded.
	if tit.Seek(ts[99] + 1) {
		t.Fatalf("expected false seeking past MaxTS")
	}
	if tit.DecodedCount() != 0 {
		t.Fatalf("expected 0 decoded points when target > MaxTS, got %d", tit.DecodedCount())
	}
	// Exact target
	if !tit.Seek(ts[50]) || tit.Value() != ts[50] {
		t.Fatalf("Seek(ts[50]) got (%v, %d), want %d", true, tit.Value(), ts[50])
	}
	// Backward seek triggers rewind
	if !tit.Seek(ts[10]) || tit.Value() != ts[10] {
		t.Fatalf("backward Seek(ts[10]) got %d, want %d", tit.Value(), ts[10])
	}
	// Between two timestamps -> lands on next timestamp >= target
	if !tit.Seek(ts[25]-1) || tit.Value() != ts[25] {
		t.Fatalf("between Seek(ts[25]-1) got %d, want %d", tit.Value(), ts[25])
	}

	// 2. Multi-block SeriesReader.Seek with blockSize=128
	blocks, _, _, err := EncodeSeriesBlocks(ts, vals, 128)
	if err != nil {
		t.Fatalf("EncodeSeriesBlocks: %v", err)
	}
	sr, err := NewSeriesReader(blocks)
	if err != nil {
		t.Fatalf("NewSeriesReader: %v", err)
	}

	// Seek to various targets across blocks.
	targets := []int{0, 1, 127, 128, 129, 1000, 2499}
	for _, idx := range targets {
		if !sr.Seek(ts[idx]) {
			t.Fatalf("SeriesReader.Seek(ts[%d]) returned false, err=%v", idx, sr.Err())
		}
		got := sr.Value()
		if got.TS != ts[idx] || got.Value != vals[idx] {
			t.Fatalf("SeriesReader.Seek(ts[%d]) got %+v, want (%d, %v)", idx, got, ts[idx], vals[idx])
		}
		if sr.LastSeekDecoded() > 128 {
			t.Fatalf("decoded %d points (> blockSize 128) for idx %d", sr.LastSeekDecoded(), idx)
		}
	}

	// Seek before first timestamp -> lands on index 0.
	if !sr.Seek(ts[0]-999999) || sr.Value().TS != ts[0] {
		t.Fatalf("Seek before MinTS failed: %+v", sr.Value())
	}
	// Seek past last timestamp -> false, 0 decoded.
	if sr.Seek(ts[n-1] + 1) {
		t.Fatalf("Seek past last TS unexpectedly returned true")
	}
	if sr.LastSeekDecoded() != 0 {
		t.Fatalf("expected 0 decoded when seeking past last TS, got %d", sr.LastSeekDecoded())
	}
}
