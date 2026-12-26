package bitstream

import (
	"errors"
	"io"
)

// ErrInvalidBitCount is returned when a caller requests reading or writing
// fewer than 1 or more than 64 bits in a single operation.
var ErrInvalidBitCount = errors.New("bitstream: bit count must be in [1, 64]")

// BitWriter packs 1..64-bit values MSB-first into an expandable byte buffer.
type BitWriter struct {
	buf       []byte
	cur       byte
	bitCount  uint8 // number of valid bits in cur (0..7), stored MSB-first
	totalBits int
}

// NewWriter creates a BitWriter with optional preallocated byte capacity.
func NewWriter(capBytes int) *BitWriter {
	if capBytes < 0 {
		capBytes = 0
	}
	return &BitWriter{
		buf: make([]byte, 0, capBytes),
	}
}

// Reset clears the writer while preserving the underlying buffer capacity.
func (w *BitWriter) Reset() {
	w.buf = w.buf[:0]
	w.cur = 0
	w.bitCount = 0
	w.totalBits = 0
}

// WriteBit appends a single bit (the least-significant bit of b).
func (w *BitWriter) WriteBit(b uint8) {
	w.cur |= (b & 1) << (7 - w.bitCount)
	w.bitCount++
	w.totalBits++
	if w.bitCount == 8 {
		w.buf = append(w.buf, w.cur)
		w.cur = 0
		w.bitCount = 0
	}
}

// WriteBits appends the lowest nbits (1..64) of v in MSB-first order.
func (w *BitWriter) WriteBits(v uint64, nbits uint8) error {
	if nbits == 0 || nbits > 64 {
		return ErrInvalidBitCount
	}
	if nbits < 64 {
		v &= (uint64(1) << nbits) - 1
	}

	w.totalBits += int(nbits)
	for nbits > 0 {
		avail := 8 - w.bitCount
		if nbits >= avail {
			shift := nbits - avail
			w.cur |= byte(v >> shift)
			w.buf = append(w.buf, w.cur)
			w.cur = 0
			w.bitCount = 0
			nbits -= avail
			if nbits > 0 {
				v &= (uint64(1) << nbits) - 1
			}
		} else {
			shift := avail - nbits
			w.cur |= byte(v << shift)
			w.bitCount += nbits
			nbits = 0
		}
	}
	return nil
}

// BitsWritten returns the exact number of bits written so far (excluding padding).
func (w *BitWriter) BitsWritten() int {
	return w.totalBits
}

// Flush pads any remaining partial byte with zero bits and returns the final buffer.
// After Flush, the writer is aligned to a byte boundary.
func (w *BitWriter) Flush() []byte {
	if w.bitCount > 0 {
		w.buf = append(w.buf, w.cur)
		w.cur = 0
		w.bitCount = 0
	}
	return w.buf
}

// Bytes returns a copy of all written bytes (including a zero-padded final partial byte
// if present) without mutating writer state.
func (w *BitWriter) Bytes() []byte {
	n := len(w.buf)
	if w.bitCount > 0 {
		n++
	}
	out := make([]byte, n)
	copy(out, w.buf)
	if w.bitCount > 0 {
		out[len(w.buf)] = w.cur
	}
	return out
}

// BitReader unpacks 1..64-bit values MSB-first from a byte slice with strict bounds checks.
type BitReader struct {
	buf     []byte
	bytePos int
	bitPos  uint8 // bits already consumed in buf[bytePos] (0..7)
}

// NewReader creates a BitReader over buf.
func NewReader(buf []byte) *BitReader {
	return &BitReader{buf: buf}
}

// Reset rebinds the reader to buf and rewinds to bit offset 0 without allocations.
func (r *BitReader) Reset(buf []byte) {
	r.buf = buf
	r.bytePos = 0
	r.bitPos = 0
}

// Rewind resets the read cursor to the start of the current buffer.
func (r *BitReader) Rewind() {
	r.bytePos = 0
	r.bitPos = 0
}

// RemainingBits returns the number of unread bits remaining in the buffer.
func (r *BitReader) RemainingBits() int {
	if r.bytePos >= len(r.buf) {
		return 0
	}
	return (len(r.buf)-r.bytePos)*8 - int(r.bitPos)
}

// RemainingBytes returns the number of whole unread bytes remaining.
func (r *BitReader) RemainingBytes() int {
	if r.bytePos >= len(r.buf) {
		return 0
	}
	return len(r.buf) - r.bytePos
}

// ReadBit reads and returns the next single bit (0 or 1), or io.ErrUnexpectedEOF.
func (r *BitReader) ReadBit() (uint8, error) {
	if r.bytePos >= len(r.buf) {
		return 0, io.ErrUnexpectedEOF
	}
	b := (r.buf[r.bytePos] >> (7 - r.bitPos)) & 1
	r.bitPos++
	if r.bitPos == 8 {
		r.bitPos = 0
		r.bytePos++
	}
	return b, nil
}

// ReadBits reads nbits (1..64) MSB-first into the lowest nbits of the returned uint64.
// Returns io.ErrUnexpectedEOF if fewer than nbits remain in the buffer.
func (r *BitReader) ReadBits(nbits uint8) (uint64, error) {
	if nbits == 0 || nbits > 64 {
		return 0, ErrInvalidBitCount
	}
	remBytes := len(r.buf) - r.bytePos
	if remBytes <= 0 {
		return 0, io.ErrUnexpectedEOF
	}
	// Guard against integer overflow on huge slices; if remBytes <= 9 check exact bit count.
	if remBytes <= 9 && remBytes*8-int(r.bitPos) < int(nbits) {
		return 0, io.ErrUnexpectedEOF
	}

	var out uint64
	for nbits > 0 {
		avail := 8 - r.bitPos
		mask := byte((uint16(1) << avail) - 1)
		curByte := r.buf[r.bytePos] & mask
		if nbits >= avail {
			out = (out << avail) | uint64(curByte)
			nbits -= avail
			r.bitPos = 0
			r.bytePos++
		} else {
			shift := avail - nbits
			out = (out << nbits) | uint64(curByte>>shift)
			r.bitPos += nbits
			nbits = 0
		}
	}
	return out, nil
}

// CheckZeroPadding verifies that at most 7 trailing padding bits remain and all of them are 0.
func (r *BitReader) CheckZeroPadding() bool {
	rem := r.RemainingBits()
	if rem == 0 {
		return true
	}
	if rem >= 8 {
		return false
	}
	// rem is in 1..7, so r.bytePos == len(r.buf)-1 and r.bitPos == 8-rem
	mask := byte((uint16(1) << uint8(rem)) - 1)
	return (r.buf[r.bytePos] & mask) == 0
}
