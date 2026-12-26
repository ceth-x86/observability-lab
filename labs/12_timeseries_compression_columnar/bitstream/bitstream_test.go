package bitstream

import (
	"errors"
	"io"
	"math/rand"
	"testing"
)

func TestBitWriterReaderAllWidths(t *testing.T) {
	rng := rand.New(rand.NewSource(12345))

	type item struct {
		val   uint64
		nbits uint8
	}
	items := make([]item, 0, 500)
	bw := NewWriter(0)

	// Explicitly cover every bit width from 1 to 64, including boundary bit patterns.
	for w := uint8(1); w <= 64; w++ {
		var mask uint64
		if w == 64 {
			mask = ^uint64(0)
		} else {
			mask = (uint64(1) << w) - 1
		}
		for _, v := range []uint64{0, 1, mask, rng.Uint64() & mask} {
			if err := bw.WriteBits(v, w); err != nil {
				t.Fatalf("WriteBits(%d, %d) failed: %v", v, w, err)
			}
			items = append(items, item{val: v, nbits: w})
		}
	}

	// Mix single-bit writes too.
	for i := 0; i < 37; i++ {
		b := uint8(i & 1)
		bw.WriteBit(b)
		items = append(items, item{val: uint64(b), nbits: 1})
	}

	raw := bw.Flush()
	br := NewReader(raw)
	for idx, it := range items {
		got, err := br.ReadBits(it.nbits)
		if err != nil {
			t.Fatalf("item %d (nbits=%d): ReadBits error: %v", idx, it.nbits, err)
		}
		if got != it.val {
			t.Fatalf("item %d (nbits=%d): got 0x%x, want 0x%x", idx, it.nbits, got, it.val)
		}
	}
	if !br.CheckZeroPadding() {
		t.Fatalf("expected valid zero padding, remaining bits=%d", br.RemainingBits())
	}

	// Reading past the end must return io.ErrUnexpectedEOF without panic.
	if rem := br.RemainingBits(); rem > 0 {
		if _, err := br.ReadBits(uint8(rem)); err != nil {
			t.Fatalf("draining remaining %d bits failed: %v", rem, err)
		}
	}
	if _, err := br.ReadBit(); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("ReadBit past EOF: got %v, want io.ErrUnexpectedEOF", err)
	}
	if _, err := br.ReadBits(1); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("ReadBits(1) past EOF: got %v, want io.ErrUnexpectedEOF", err)
	}
}

func TestInvalidBitCountsAndBounds(t *testing.T) {
	bw := NewWriter(8)
	if err := bw.WriteBits(1, 0); !errors.Is(err, ErrInvalidBitCount) {
		t.Fatalf("WriteBits(0): got %v, want ErrInvalidBitCount", err)
	}
	if err := bw.WriteBits(1, 65); !errors.Is(err, ErrInvalidBitCount) {
		t.Fatalf("WriteBits(65): got %v, want ErrInvalidBitCount", err)
	}

	br := NewReader([]byte{0xAA})
	if _, err := br.ReadBits(0); !errors.Is(err, ErrInvalidBitCount) {
		t.Fatalf("ReadBits(0): got %v, want ErrInvalidBitCount", err)
	}
	if _, err := br.ReadBits(65); !errors.Is(err, ErrInvalidBitCount) {
		t.Fatalf("ReadBits(65): got %v, want ErrInvalidBitCount", err)
	}
	if _, err := br.ReadBits(9); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("ReadBits(9) on 1-byte buffer: got %v, want io.ErrUnexpectedEOF", err)
	}
	if br.RemainingBits() != 8 {
		t.Fatalf("failed ReadBits should not advance cursor; remaining=%d", br.RemainingBits())
	}

	// Empty reader must return io.ErrUnexpectedEOF without panicking.
	empty := NewReader(nil)
	if _, err := empty.ReadBit(); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("empty ReadBit: got %v, want io.ErrUnexpectedEOF", err)
	}
	if _, err := empty.ReadBits(64); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("empty ReadBits(64): got %v, want io.ErrUnexpectedEOF", err)
	}
}

func TestCheckZeroPaddingDetectsNonZeroTrailingBit(t *testing.T) {
	bw := NewWriter(4)
	_ = bw.WriteBits(0b101, 3)
	raw := bw.Flush()
	raw[0] |= 0x01 // corrupt padding bit

	br := NewReader(raw)
	if _, err := br.ReadBits(3); err != nil {
		t.Fatalf("ReadBits(3) error: %v", err)
	}
	if br.CheckZeroPadding() {
		t.Fatalf("expected CheckZeroPadding() == false for corrupted padding bit")
	}
}
