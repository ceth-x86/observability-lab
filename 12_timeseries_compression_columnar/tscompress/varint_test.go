package tscompress

import (
	"bytes"
	"errors"
	"io"
	"math"
	"slices"
	"testing"
)

// Round-trip tests only prove that the encoder and decoder agree with each other. The tests in
// this file pin the wire format itself: which bytes are written, and how many of them.

// nineThen returns nine copies of b followed by last: the layout of every 10-byte varint used here.
func nineThen(b, last byte) []byte {
	return append(bytes.Repeat([]byte{b}, 9), last)
}

func TestUvarintGoldenBytes(t *testing.T) {
	// Each byte carries 7 value bits, lowest group first; the high bit (0x80) means "more follows".
	for _, tc := range []struct {
		name string
		v    uint64
		want []byte
	}{
		{"zero still takes one byte", 0, []byte{0x00}},
		{"one", 1, []byte{0x01}},
		{"largest 1-byte value", 127, []byte{0x7f}},
		{"smallest 2-byte value", 128, []byte{0x80, 0x01}},
		// 300 = 2*128 + 44: low group 44 = 0x2c, plus the continuation bit = 0xac, then 0x02.
		{"300", 300, []byte{0xac, 0x02}},
		{"largest 2-byte value", 1<<14 - 1, []byte{0xff, 0x7f}},
		{"smallest 3-byte value", 1 << 14, []byte{0x80, 0x80, 0x01}},
		{"largest 9-byte value", 1<<63 - 1, nineThen(0xff, 0x7f)[1:]},
		// 9 bytes hold 63 bits, so the 64th bit needs a tenth byte.
		{"smallest 10-byte value", 1 << 63, nineThen(0x80, 0x01)},
		{"MaxUint64", math.MaxUint64, nineThen(0xff, 0x01)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := AppendUvarint(nil, tc.v); !bytes.Equal(got, tc.want) {
				t.Fatalf("AppendUvarint(%d) = % x, want % x", tc.v, got, tc.want)
			}

			// A trailing byte belongs to the next value: it must be neither read nor counted.
			got, n, err := DecodeUvarint(append(slices.Clone(tc.want), 0xff))
			if err != nil {
				t.Fatalf("DecodeUvarint(% x): %v", tc.want, err)
			}
			if got != tc.v || n != len(tc.want) {
				t.Fatalf("DecodeUvarint(% x) = %d in %d bytes, want %d in %d bytes", tc.want, got, n, tc.v, len(tc.want))
			}
		})
	}
}

func TestZigZagGoldenBytes(t *testing.T) {
	// A plain uint64(v) cast also round-trips, but stores -1 in 10 bytes. ZigZag must keep
	// values close to zero short regardless of their sign.
	for _, tc := range []struct {
		v      int64
		zigzag uint64
		want   []byte
	}{
		{0, 0, []byte{0x00}},
		{-1, 1, []byte{0x01}},
		{1, 2, []byte{0x02}},
		{-2, 3, []byte{0x03}},
		{2, 4, []byte{0x04}},
		// The sign takes one bit, so one byte covers -64..63 rather than 0..127.
		{63, 126, []byte{0x7e}},
		{-64, 127, []byte{0x7f}},
		{64, 128, []byte{0x80, 0x01}},
		{-65, 129, []byte{0x81, 0x01}},
		{math.MaxInt64, math.MaxUint64 - 1, append([]byte{0xfe}, nineThen(0xff, 0x01)[1:]...)},
		{math.MinInt64, math.MaxUint64, nineThen(0xff, 0x01)},
	} {
		if got := ZigZagEncode(tc.v); got != tc.zigzag {
			t.Errorf("ZigZagEncode(%d) = %d, want %d", tc.v, got, tc.zigzag)
		}
		if got := ZigZagDecode(tc.zigzag); got != tc.v {
			t.Errorf("ZigZagDecode(%d) = %d, want %d", tc.zigzag, got, tc.v)
		}
		if got := EncodeVarintZigZagInt64([]int64{tc.v}); !bytes.Equal(got, tc.want) {
			t.Errorf("EncodeVarintZigZagInt64(%d) = % x, want % x", tc.v, got, tc.want)
		}
	}
}

// checkSliceCodec compares both directions of a whole-slice codec with the expected bytes.
func checkSliceCodec[T comparable](
	t *testing.T, encode func([]T) []byte, decode func([]byte, uint32) ([]T, error), vals []T, want []byte,
) {
	t.Helper()
	if got := encode(vals); !bytes.Equal(got, want) {
		t.Errorf("encode(%v) = % x, want % x", vals, got, want)
	}
	got, err := decode(want, uint32(len(vals)))
	if err != nil {
		t.Errorf("decode(% x): %v", want, err)
	} else if !slices.Equal(got, vals) {
		t.Errorf("decode(% x) = %v, want %v", want, got, vals)
	}
}

func TestVarintSliceGoldenBytes(t *testing.T) {
	t.Run("uint64", func(t *testing.T) {
		checkSliceCodec(t, EncodeVarintUint64, DecodeVarintUint64, nil, nil)
		checkSliceCodec(t, EncodeVarintUint64, DecodeVarintUint64,
			[]uint64{1, 300, 0}, []byte{0x01, 0xac, 0x02, 0x00})
	})
	t.Run("zigzag", func(t *testing.T) {
		checkSliceCodec(t, EncodeVarintZigZagInt64, DecodeVarintZigZagInt64, nil, nil)
		checkSliceCodec(t, EncodeVarintZigZagInt64, DecodeVarintZigZagInt64,
			[]int64{-1, 64, 1}, []byte{0x01, 0x80, 0x01, 0x02})
	})
	t.Run("delta", func(t *testing.T) {
		checkSliceCodec(t, EncodeDeltaZigZagInt64, DecodeDeltaZigZagInt64, nil, nil)
		// Stored as 1000, +10, -5. ZigZag turns these into 2000, 20, 9.
		checkSliceCodec(t, EncodeDeltaZigZagInt64, DecodeDeltaZigZagInt64,
			[]int64{1000, 1010, 1005}, []byte{0xd0, 0x0f, 0x14, 0x09})
		// MaxInt64 - MinInt64 wraps around to -1, so the widest possible jump costs one byte.
		checkSliceCodec(t, EncodeDeltaZigZagInt64, DecodeDeltaZigZagInt64,
			[]int64{math.MinInt64, math.MaxInt64}, append(nineThen(0xff, 0x01), 0x01))
	})
}

func TestVarintSliceDecodeErrors(t *testing.T) {
	decoders := []struct {
		name   string
		decode func([]byte, uint32) error
	}{
		{"uint64", func(p []byte, n uint32) error { _, err := DecodeVarintUint64(p, n); return err }},
		{"zigzag", func(p []byte, n uint32) error { _, err := DecodeVarintZigZagInt64(p, n); return err }},
		{"delta", func(p []byte, n uint32) error { _, err := DecodeDeltaZigZagInt64(p, n); return err }},
	}
	for _, tc := range []struct {
		name    string
		payload []byte
		count   uint32
		want    error
	}{
		{"zero count with leftover bytes", []byte{0x01}, 0, ErrCountMismatch},
		{"fewer values than bytes", []byte{0x01, 0x02}, 1, ErrCountMismatch},
		{"fewer bytes than values", []byte{0x01}, 2, io.ErrUnexpectedEOF},
		{"last varint is cut off", []byte{0x01, 0x80}, 2, io.ErrUnexpectedEOF},
		{"tenth byte overflows", nineThen(0x80, 0x02), 1, ErrVarintOverflow},
	} {
		for _, d := range decoders {
			t.Run(d.name+"/"+tc.name, func(t *testing.T) {
				if err := d.decode(tc.payload, tc.count); !errors.Is(err, tc.want) {
					t.Fatalf("decode(% x, count=%d) error = %v, want %v", tc.payload, tc.count, err, tc.want)
				}
			})
		}
	}
}
