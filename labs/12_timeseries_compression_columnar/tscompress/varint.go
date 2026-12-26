package tscompress

import "io"

// MaxVarintLen64 is the maximum number of bytes in a 64-bit unsigned LEB128 varint.
const MaxVarintLen64 = 10

// ZigZagEncode maps signed int64 to unsigned uint64 so small-magnitude negative numbers
// have small unsigned representations: 0->0, -1->1, 1->2, -2->3, ...
func ZigZagEncode(v int64) uint64 {
	return uint64((v << 1) ^ (v >> 63))
}

// ZigZagDecode reverses ZigZagEncode across the full int64 range including MinInt64/MaxInt64.
func ZigZagDecode(u uint64) int64 {
	return int64((u >> 1) ^ -(u & 1))
}

// AppendUvarint appends v as an unsigned LEB128 varint to dst.
func AppendUvarint(dst []byte, v uint64) []byte {
	for v >= 0x80 {
		dst = append(dst, byte(v)|0x80)
		v >>= 7
	}
	return append(dst, byte(v))
}

// DecodeUvarint reads a single unsigned LEB128 varint from src.
// Returns (value, bytesRead, error). Strict bounds and 64-bit overflow checks are enforced.
func DecodeUvarint(src []byte) (uint64, int, error) {
	var x uint64
	var s uint
	for i, b := range src {
		if i == MaxVarintLen64-1 {
			// 10th byte: only bit 0 is valid (value 0 or 1); continuation bit or bits 1..6 overflow uint64.
			if b > 1 {
				return 0, 0, ErrVarintOverflow
			}
			return x | uint64(b)<<s, i + 1, nil
		}
		if b < 0x80 {
			return x | uint64(b)<<s, i + 1, nil
		}
		x |= uint64(b&0x7f) << s
		s += 7
	}
	return 0, 0, io.ErrUnexpectedEOF
}

// EncodeVarintUint64 encodes a slice of uint64 values using LEB128 varints.
func EncodeVarintUint64(vals []uint64) []byte {
	if len(vals) == 0 {
		return nil
	}
	buf := make([]byte, 0, len(vals)*2)
	for _, v := range vals {
		buf = AppendUvarint(buf, v)
	}
	return buf
}

// DecodeVarintUint64 decodes count LEB128 uint64 values from payload.
func DecodeVarintUint64(payload []byte, count uint32) ([]uint64, error) {
	if count == 0 {
		if len(payload) != 0 {
			return nil, ErrCountMismatch
		}
		return nil, nil
	}
	if uint64(len(payload)) < uint64(count) {
		return nil, io.ErrUnexpectedEOF
	}
	out := make([]uint64, 0, count)
	off := 0
	for i := uint32(0); i < count; i++ {
		v, n, err := DecodeUvarint(payload[off:])
		if err != nil {
			return nil, err
		}
		off += n
		out = append(out, v)
	}
	if off != len(payload) {
		return nil, ErrCountMismatch
	}
	return out, nil
}

// EncodeVarintZigZagInt64 encodes signed int64 values using ZigZag + LEB128 varint.
func EncodeVarintZigZagInt64(vals []int64) []byte {
	if len(vals) == 0 {
		return nil
	}
	buf := make([]byte, 0, len(vals)*2)
	for _, v := range vals {
		buf = AppendUvarint(buf, ZigZagEncode(v))
	}
	return buf
}

// DecodeVarintZigZagInt64 decodes count ZigZag + LEB128 int64 values from payload.
func DecodeVarintZigZagInt64(payload []byte, count uint32) ([]int64, error) {
	if count == 0 {
		if len(payload) != 0 {
			return nil, ErrCountMismatch
		}
		return nil, nil
	}
	if uint64(len(payload)) < uint64(count) {
		return nil, io.ErrUnexpectedEOF
	}
	out := make([]int64, 0, count)
	off := 0
	for i := uint32(0); i < count; i++ {
		u, n, err := DecodeUvarint(payload[off:])
		if err != nil {
			return nil, err
		}
		off += n
		out = append(out, ZigZagDecode(u))
	}
	if off != len(payload) {
		return nil, ErrCountMismatch
	}
	return out, nil
}

// EncodeDeltaZigZagInt64 encodes int64 values by first-order delta + ZigZag + LEB128 varint.
// Uses modular 64-bit arithmetic so MinInt64/MaxInt64 transitions round-trip losslessly.
func EncodeDeltaZigZagInt64(vals []int64) []byte {
	if len(vals) == 0 {
		return nil
	}
	buf := make([]byte, 0, len(vals)*2)
	buf = AppendUvarint(buf, ZigZagEncode(vals[0]))
	prev := vals[0]
	for i := 1; i < len(vals); i++ {
		delta := int64(uint64(vals[i]) - uint64(prev))
		buf = AppendUvarint(buf, ZigZagEncode(delta))
		prev = vals[i]
	}
	return buf
}

// DecodeDeltaZigZagInt64 decodes count delta + ZigZag + LEB128 int64 values from payload.
func DecodeDeltaZigZagInt64(payload []byte, count uint32) ([]int64, error) {
	if count == 0 {
		if len(payload) != 0 {
			return nil, ErrCountMismatch
		}
		return nil, nil
	}
	if uint64(len(payload)) < uint64(count) {
		return nil, io.ErrUnexpectedEOF
	}
	out := make([]int64, 0, count)
	off := 0
	var prev int64
	for i := uint32(0); i < count; i++ {
		u, n, err := DecodeUvarint(payload[off:])
		if err != nil {
			return nil, err
		}
		off += n
		d := ZigZagDecode(u)
		if i == 0 {
			prev = d
		} else {
			prev = int64(uint64(prev) + uint64(d))
		}
		out = append(out, prev)
	}
	if off != len(payload) {
		return nil, ErrCountMismatch
	}
	return out, nil
}
