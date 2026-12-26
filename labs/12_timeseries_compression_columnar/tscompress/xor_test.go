package tscompress

import (
	"encoding/binary"
	"io"
	"math"
	"slices"
	"strings"
	"testing"
)

// The round-trip test in codecs_test.go passes even if the encoder never reuses a window and the
// data grows. The tests in this file pin the bits themselves, the statistics and the errors of the
// decoder.

// xorPayload builds the expected payload by hand, without BitWriter: the first value as 8
// big-endian bytes, then bits (see appendBits).
func xorPayload(first uint64, bits string) []byte {
	return appendBits(binary.BigEndian.AppendUint64(nil, first), bits)
}

// checkXORCodec takes values as raw IEEE-754 bits, because NaN != NaN and -0.0 == 0.0. bits is
// everything after the first value.
func checkXORCodec(t *testing.T, vals []uint64, bits string) {
	t.Helper()
	encode := func(vals []uint64) []byte {
		floats := make([]float64, len(vals))
		for i, v := range vals {
			floats[i] = math.Float64frombits(v)
		}
		got, stats, err := EncodeGorillaXOR(floats)
		if err != nil {
			t.Errorf("EncodeGorillaXOR(%x): %v", vals, err)
		}
		if want := 64 + len(strings.ReplaceAll(bits, " ", "")); stats.TotalBits != want {
			t.Errorf("EncodeGorillaXOR(%x): TotalBits = %d, want %d", vals, stats.TotalBits, want)
		}
		return got
	}
	decode := func(payload []byte, count uint32) ([]uint64, error) {
		floats, err := DecodeGorillaXOR(payload, count)
		var got []uint64
		for _, f := range floats {
			got = append(got, math.Float64bits(f))
		}
		return got, err
	}
	checkSliceCodec(t, encode, decode, vals, xorPayload(vals[0], bits))
}

func TestXORGoldenBytes(t *testing.T) {
	// Only the top 16 bits of these numbers are not zero:
	//   12 = 4028, 24 = 4038, 15 = 402e, 14 = 402c.
	vals := []float64{12, 12, 24, 15, 14}
	raw := make([]uint64, len(vals))
	for i, v := range vals {
		raw[i] = math.Float64bits(v)
	}

	// A new window is 11, then 5 bits of leading zeros, 6 bits of width minus one, and the value.
	steps := []string{
		"0",                    // 12 -> 12: nothing changed, 1 bit
		"11 01011 000000 1",    // 12 -> 24: XOR 0010, 11 leading zeros, width 1, 14 bits
		"11 01011 000011 1011", // 24 -> 15: XOR 0016 needs width 4, so a new window, 17 bits
		"10 0001",              // 15 -> 14: XOR 0002 fits into that window, 6 bits
	}
	for n := 0; n <= len(steps); n++ {
		checkXORCodec(t, raw[:n+1], strings.Join(steps[:n], " "))
	}

	// The same series as literal bytes, to check xorPayload itself: 102 bits in 13 bytes.
	got, _, err := EncodeGorillaXOR(vals)
	want := []byte{0x40, 0x28, 0, 0, 0, 0, 0, 0, 0x6b, 0x03, 0xac, 0x3b, 0x84}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("EncodeGorillaXOR(%v) = % x, %v, want % x", vals, got, err, want)
	}
}

func TestXORWindowGoldenBits(t *testing.T) {
	zeros := strings.Repeat("0", 64)
	for _, tc := range []struct {
		name string
		xors []uint64 // XOR of each value with the one before it
		bits string
	}{
		// 6 bits cannot hold 64, so the width is stored minus one.
		{"widest window", []uint64{1<<63 | 1}, "11 00000 111111 1" + zeros[:62] + "1"},
		{"sign bit only", []uint64{1 << 63}, "11 00000 000000 1"},
		// 5 bits hold at most 31 leading zeros. Any further zeros become part of the value.
		{"31 leading zeros", []uint64{1 << 32}, "11 11111 000000 1"},
		{"32 leading zeros", []uint64{1 << 31}, "11 11111 000001 01"},
		{"63 leading zeros", []uint64{1}, "11 11111 100000" + zeros[:32] + "1"},

		// 0xf0<<48 has 8 leading and 52 trailing zeros, so its window is 4 bits wide.
		{"same window", []uint64{0xf0 << 48, 0x90 << 48}, "11 01000 000011 1111  10 1001"},
		{"one bit past the left edge", []uint64{0xf0 << 48, 0x1f0 << 48},
			"11 01000 000011 1111  11 00111 000100 11111"},
		{"one bit past the right edge", []uint64{0xf0 << 48, 0xf8 << 48},
			"11 01000 000011 1111  11 01000 000100 11111"},
		{"an equal value keeps the window", []uint64{0xf0 << 48, 0, 0xf0 << 48},
			"11 01000 000011 1111  0  10 1111"},
		{"reuse does not shrink the window", []uint64{0xf0 << 48, 0x20 << 48, 0xf0 << 48},
			"11 01000 000011 1111  10 0010  10 1111"},
		{"a new window replaces the old one", []uint64{0xf0 << 48, 0x0f << 48, 0xf0 << 48},
			"11 01000 000011 1111  11 01100 000011 1111  11 01000 000011 1111"},
		// The encoder never compares costs: a new window would take 14 bits here instead of 66.
		{"a wide window is reused even at a loss", []uint64{1<<63 | 1, 1 << 63},
			"11 00000 111111 1" + zeros[:62] + "1  10 1" + zeros[:63]},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// The first value is not zero, so a codec that stores values instead of XORs fails.
			vals := []uint64{math.Float64bits(1.5)}
			for _, x := range tc.xors {
				vals = append(vals, vals[len(vals)-1]^x)
			}
			checkXORCodec(t, vals, tc.bits)
		})
	}
}

func TestXORStats(t *testing.T) {
	// topBits returns two values whose XOR is n bits wide and starts at the top bit.
	topBits := func(n int) []float64 {
		return []float64{0, math.Float64frombits(^uint64(0) << (64 - n))}
	}
	for _, tc := range []struct {
		name string
		vals []float64
		want XORStats
	}{
		{"no values", nil, XORStats{}},
		{"one value", []float64{12}, XORStats{Samples: 1, TotalBits: 64}},
		{"every prefix", []float64{12, 12, 24, 15, 14},
			XORStats{Samples: 5, ZeroXOR: 1, ReusedWindow: 1, NewWindow: 2, TotalBits: 102}},
		{"47 bits", topBits(47), XORStats{Samples: 2, NewWindow: 1, TotalBits: 64 + 13 + 47}},
		{"48 bits", topBits(48), XORStats{Samples: 2, NewWindow: 1, WideXOR: 1, TotalBits: 64 + 13 + 48}},
		{"55 bits", topBits(55), XORStats{Samples: 2, NewWindow: 1, WideXOR: 1, TotalBits: 64 + 13 + 55}},
		{"56 bits", topBits(56),
			XORStats{Samples: 2, NewWindow: 1, WideXOR: 1, FullOrNear64XOR: 1, TotalBits: 64 + 13 + 56}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, got, err := EncodeGorillaXOR(tc.vals)
			if err != nil || got != tc.want {
				t.Errorf("EncodeGorillaXOR(%v) stats = %+v, %v, want %+v", tc.vals, got, err, tc.want)
			}
		})
	}
}

func TestXORDecodeErrors(t *testing.T) {
	// after returns a valid first value followed by the given bits.
	after := func(bits string) []byte { return xorPayload(math.Float64bits(12), bits) }
	header := after("")

	checkDecodeErrors(t, DecodeGorillaXOR, []decodeErrorCase{
		{"zero count with leftover bytes", header, 0, ErrCountMismatch},
		{"empty payload", nil, 1, io.ErrUnexpectedEOF},
		{"first value is cut off", header[:7], 1, io.ErrUnexpectedEOF},
		{"second value is missing", header, 2, io.ErrUnexpectedEOF},
		{"huge count", header, math.MaxUint32, io.ErrUnexpectedEOF},

		// Each leading 0 is one more value; they move the cut to the end of a byte.
		{"fifth value is missing", after("11 01011 000000 1  0 0"), 5, io.ErrUnexpectedEOF},
		{"prefix is cut off after 1", after("0000000 1"), 9, io.ErrUnexpectedEOF},
		{"new window is missing", after("000000 11"), 8, io.ErrUnexpectedEOF},
		{"leading zeros are cut off", after("00 11 0101"), 4, io.ErrUnexpectedEOF},
		{"width is cut off", after("11 01011 0"), 2, io.ErrUnexpectedEOF},
		{"value is cut off", after("11 01011 000011 101"), 2, io.ErrUnexpectedEOF},
		{"value in a reused window is cut off", after("11 01011 000011 1011  0000  10 0"), 7, io.ErrUnexpectedEOF},

		{"reuse before any window", after("10"), 2, ErrCorruptPayload},
		{"reuse after an equal value but before any window", after("0 10"), 3, ErrCorruptPayload},
		// Leading zeros and width add up to 65. A sum of 64 is valid, see TestXORWindowGoldenBits.
		{"window of 1+64 bits", after("11 00001 111111" + strings.Repeat("0", 64)), 2, ErrCorruptPayload},
		{"window of 31+34 bits", after("11 11111 100001" + strings.Repeat("0", 34)), 2, ErrCorruptPayload},

		{"more values than count 1", after("11 01011 000000 1"), 1, ErrCountMismatch},
		{"more values than count 2", after("11 01011 000000 1  0  10 1"), 2, ErrCountMismatch},
		{"extra zero byte", append(slices.Clone(header), 0x00), 1, ErrCountMismatch},
		{"padding after an equal value is not zero", after("0 0000001"), 2, ErrCountMismatch},
		{"padding after a changed value is not zero", after("11 01011 000000 1 01"), 2, ErrCountMismatch},
		// One bit for the second value and seven padding bits: the raw payload cannot tell padding
		// from equal values, so a count that is too large is noticed only past the whole byte.
		{"count is past the padding", after("0"), 10, io.ErrUnexpectedEOF},
	})
}
