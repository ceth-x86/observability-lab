package tscompress

import (
	"encoding/binary"
	"io"
	"math"
	"slices"
	"strings"
	"testing"
)

// The tests in codecs_test.go check that timestamps survive a round trip and how many bits each
// bucket takes. The tests in this file pin the bits themselves and the errors of the decoder.

// dodPayload builds the expected payload by hand, without BitWriter: the first timestamp and the
// first delta as 8 big-endian bytes each, then bits (see appendBits).
func dodPayload(first, delta int64, bits string) []byte {
	out := binary.BigEndian.AppendUint64(nil, uint64(first))
	out = binary.BigEndian.AppendUint64(out, uint64(delta))
	return appendBits(out, bits)
}

// appendBits appends bits to whole bytes. bits is a string of 0s and 1s where spaces are ignored.
// The last byte is padded with zeros.
func appendBits(out []byte, bits string) []byte {
	for i, c := range strings.ReplaceAll(bits, " ", "") {
		if i%8 == 0 {
			out = append(out, 0)
		}
		if c == '1' {
			out[len(out)-1] |= 0x80 >> (i % 8)
		}
	}
	return out
}

func checkDoDCodec(t *testing.T, ts []int64, want []byte) {
	t.Helper()
	encode := func(ts []int64) []byte {
		got, _, err := EncodeDoDTimestamps(ts)
		if err != nil {
			t.Errorf("EncodeDoDTimestamps(%v): %v", ts, err)
		}
		return got
	}
	checkSliceCodec(t, encode, DecodeDoDTimestamps, ts, want)
}

func TestDoDGoldenBytes(t *testing.T) {
	for _, tc := range []struct {
		name string
		ts   []int64
		want []byte
	}{
		{"no timestamps", nil, nil},
		{"one timestamp is stored whole", []int64{1000}, []byte{0, 0, 0, 0, 0, 0, 0x03, 0xe8}},
		{"first delta is stored whole", []int64{1000, 16000},
			[]byte{0, 0, 0, 0, 0, 0, 0x03, 0xe8, 0, 0, 0, 0, 0, 0, 0x3a, 0x98}},
		// The third timestamp is 1 ms late: DoD = 1 is stored as 1+8191 = 8192, so the bits are
		// 10 (prefix) and 10000000000000 (value).
		{"1 ms late", []int64{1000, 16000, 31001},
			[]byte{0, 0, 0, 0, 0, 0, 0x03, 0xe8, 0, 0, 0, 0, 0, 0, 0x3a, 0x98, 0xa0, 0x00}},
		{"steady step takes one bit per timestamp",
			[]int64{0, 10, 20, 30, 40, 50, 60, 70, 80, 90, 100}, dodPayload(0, 10, "00000000 0")},
		// Deltas are 10, 10, 11, 11, 10, so DoDs are 0, 1, 0, -1. Values do not start at byte edges.
		{"different buckets in a row", []int64{0, 10, 20, 31, 42, 52},
			dodPayload(0, 10, "0  10 10000000000000  0  10 01111111111110")},
		// Both deltas wrap around: MaxInt64 - MinInt64 = -1 and MinInt64 - MaxInt64 = 1, so DoD = 2.
		{"widest jumps wrap around", []int64{math.MinInt64, math.MaxInt64, math.MinInt64},
			dodPayload(math.MinInt64, -1, "10 10000000000001")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkDoDCodec(t, tc.ts, tc.want)
		})
	}
}

func TestDoDBucketGoldenBits(t *testing.T) {
	// The 14, 17 and 20-bit buckets store the distance from the lower edge of their range, so the
	// lower edge is all zeros and the upper edge is all ones. Prometheus writes the low bits of the
	// DoD itself instead, so its bytes differ although the ranges are the same.
	zeros, ones := strings.Repeat("0", 64), strings.Repeat("1", 64)
	for _, tc := range []struct {
		dod  int64
		bits string
	}{
		{0, "0"},

		{-8191, "10" + zeros[:14]},
		{-1, "10 01111111111110"},
		{1, "10 10000000000000"},
		{8192, "10" + ones[:14]},

		{-65535, "110" + zeros[:17]},
		{-8192, "110 01101111111111111"}, // -8192 + 65535 = 57343
		{8193, "110 10010000000000000"},  // 8193 + 65535 = 73728
		{65536, "110" + ones[:17]},

		{-524287, "1110" + zeros[:20]},
		{-65536, "1110 01101111111111111111"}, // -65536 + 524287 = 458751
		{65537, "1110 10010000000000000000"},  // 65537 + 524287 = 589824
		{524288, "1110" + ones[:20]},

		// The last bucket stores the DoD as is, in two's complement.
		{-524288, "1111" + ones[:45] + zeros[:19]},
		{524289, "1111" + zeros[:44] + "10000000000000000001"},
		{math.MinInt64, "1111 1" + zeros[:63]},
		{math.MaxInt64, "1111 0" + ones[:63]},
	} {
		// With a zero first delta, the third timestamp equals the DoD.
		checkDoDCodec(t, []int64{0, 0, tc.dod}, dodPayload(0, 0, tc.bits))
	}
}

func TestDoDDecodeErrors(t *testing.T) {
	// after returns a valid first timestamp and first delta followed by the given bits.
	after := func(bits string) []byte { return dodPayload(1000, 15000, bits) }
	header := after("")

	checkDecodeErrors(t, DecodeDoDTimestamps, []decodeErrorCase{
		{"zero count with leftover bytes", header, 0, ErrCountMismatch},
		{"empty payload", nil, 1, io.ErrUnexpectedEOF},
		{"first timestamp is cut off", header[:7], 1, io.ErrUnexpectedEOF},
		{"first delta is missing", header[:8], 2, io.ErrUnexpectedEOF},
		{"first delta is cut off", header[:15], 2, io.ErrUnexpectedEOF},
		{"third timestamp is missing", header, 3, io.ErrUnexpectedEOF},
		{"huge count", header, math.MaxUint32, io.ErrUnexpectedEOF},

		{"fourth timestamp is missing", after("10 10000000000000"), 4, io.ErrUnexpectedEOF},
		// Each 0 is one more timestamp; they move the damaged prefix to the end of the byte.
		{"prefix is cut off after 1", after("0000000 1"), 10, io.ErrUnexpectedEOF},
		{"prefix is cut off after 11", after("000000 11"), 9, io.ErrUnexpectedEOF},
		{"prefix is cut off after 111", after("00000 111"), 8, io.ErrUnexpectedEOF},
		{"14-bit value is cut off", after("10 000000"), 3, io.ErrUnexpectedEOF},
		{"17-bit value is cut off", after("110 0000000000000"), 3, io.ErrUnexpectedEOF},
		{"20-bit value is cut off", after("1110 000000000000"), 3, io.ErrUnexpectedEOF},
		{"64-bit value is cut off", after("1111" + strings.Repeat("0", 60)), 3, io.ErrUnexpectedEOF},

		{"more timestamps than count 1", header, 1, ErrCountMismatch},
		{"more timestamps than count 2", after("10 10000000000000"), 2, ErrCountMismatch},
		{"extra zero byte", append(slices.Clone(header), 0x00), 2, ErrCountMismatch},
		{"padding is not zero", after("0 0000001"), 3, ErrCountMismatch},
		// One DoD bit and seven padding bits: the raw payload cannot tell padding from DoD = 0, so
		// a count that is too large is noticed only once the whole byte is used up.
		{"count is past the padding", after("0"), 11, io.ErrUnexpectedEOF},
	})
}
