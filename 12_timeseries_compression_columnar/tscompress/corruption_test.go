package tscompress

import (
	"encoding/binary"
	"errors"
	"io"
	"math/rand"
	"testing"
)

func buildSampleBlocks(t *testing.T) map[string][]byte {
	t.Helper()
	ts := make([]int64, 64)
	vals := make([]float64, 64)
	u64s := make([]uint64, 64)
	i64s := make([]int64, 64)
	strs := make([]string, 64)
	for i := 0; i < 64; i++ {
		ts[i] = 1_700_000_000_000 + int64(i)*15_000 + int64(i%7-3)
		vals[i] = 100.0 + float64(i)*0.25
		u64s[i] = uint64(i * 1000)
		i64s[i] = int64((i / 8) - 4)
		strs[i] = []string{"prod", "staging", "dev"}[(i/16)%3]
	}

	tsBlk, _, err := EncodeTimestampBlock(ts)
	if err != nil {
		t.Fatal(err)
	}
	fBlk, _, err := EncodeFloatBlock(vals, ts[0], ts[len(ts)-1])
	if err != nil {
		t.Fatal(err)
	}
	pairBlk, _, _, err := EncodePairBlock(ts, vals)
	if err != nil {
		t.Fatal(err)
	}
	return map[string][]byte{
		"dod_ts":        tsBlk,
		"gorilla_xor":   fBlk,
		"pair_ts_val":   pairBlk,
		"varint_u64":    EncodeUint64Block(u64s, ts[0], ts[len(ts)-1]),
		"varint_zigzag": EncodeInt64VarintBlock(i64s, ts[0], ts[len(ts)-1]),
		"delta_zigzag":  EncodeInt64DeltaBlock(i64s, ts[0], ts[len(ts)-1]),
		"rle_i64":       EncodeInt64RLEBlock(i64s, ts[0], ts[len(ts)-1]),
		"rle_str":       EncodeStringRLEBlock(strs, ts[0], ts[len(ts)-1]),
		"dict_str":      EncodeStringDictBlock(strs, ts[0], ts[len(ts)-1]),
		"dict_rle_str":  EncodeStringDictRLEBlock(strs, ts[0], ts[len(ts)-1]),
	}
}

func decodeAnyBlock(raw []byte, verifyCRC bool) error {
	var (
		blk Block
		err error
	)
	if verifyCRC {
		blk, err = ParseBlock(raw)
	} else {
		blk, err = ParseBlockUnchecked(raw)
	}
	if err != nil {
		return err
	}

	switch blk.Header.Codec {
	case CodecDoDTimestamp:
		it, err := NewTimestampIteratorFromBlock(blk)
		if err != nil {
			return err
		}
		for it.Next() {
		}
		return it.Err()
	case CodecGorillaXOR:
		it, err := NewFloatIteratorFromBlock(blk)
		if err != nil {
			return err
		}
		for it.Next() {
		}
		return it.Err()
	case CodecPairTSValue:
		it, err := NewSampleIteratorFromBlock(blk)
		if err != nil {
			return err
		}
		for it.Next() {
		}
		return it.Err()
	case CodecVarintUint64:
		it, err := NewUint64IteratorFromBlock(blk)
		if err != nil {
			return err
		}
		for it.Next() {
		}
		return it.Err()
	case CodecVarintZigZagInt64, CodecDeltaZigZagInt64, CodecRLEInt64:
		it, err := NewInt64IteratorFromBlock(blk)
		if err != nil {
			return err
		}
		for it.Next() {
		}
		return it.Err()
	case CodecRLEString, CodecDictString, CodecDictRLEString:
		it, err := NewStringIteratorFromBlock(blk)
		if err != nil {
			return err
		}
		for it.Next() {
		}
		return it.Err()
	default:
		return ErrUnknownCodec
	}
}

func TestCorruptionBitFlipsHeaderAndPayload(t *testing.T) {
	blocks := buildSampleBlocks(t)
	rng := rand.New(rand.NewSource(2026))

	for name, orig := range blocks {
		t.Run(name, func(t *testing.T) {
			// Verify clean block succeeds.
			if err := decodeAnyBlock(orig, true); err != nil {
				t.Fatalf("clean block failed: %v", err)
			}

			// 1. Flip a bit in EVERY single byte of the 36-byte header.
			for byteIdx := 0; byteIdx < HeaderSize; byteIdx++ {
				corrupted := append([]byte(nil), orig...)
				bit := uint8(rng.Intn(8))
				corrupted[byteIdx] ^= 1 << bit
				if err := decodeAnyBlock(corrupted, true); err == nil {
					t.Fatalf("header bit flip at byte %d bit %d was NOT detected", byteIdx, bit)
				}
			}

			// 2. Flip random bits in payload (64 trials per codec).
			payloadLen := len(orig) - HeaderSize
			for trial := 0; trial < 64 && payloadLen > 0; trial++ {
				corrupted := append([]byte(nil), orig...)
				byteIdx := HeaderSize + rng.Intn(payloadLen)
				bit := uint8(rng.Intn(8))
				corrupted[byteIdx] ^= 1 << bit
				if err := decodeAnyBlock(corrupted, true); err == nil {
					t.Fatalf("payload bit flip at offset %d bit %d was NOT detected", byteIdx, bit)
				}
			}
		})
	}
}

func TestCorruptionTruncationAndTrailingBytes(t *testing.T) {
	blocks := buildSampleBlocks(t)

	for name, orig := range blocks {
		t.Run(name, func(t *testing.T) {
			// Test truncation at every offset from 0 to len(orig)-1.
			for cut := 0; cut < len(orig); cut++ {
				err := decodeAnyBlock(orig[:cut], true)
				if err == nil {
					t.Fatalf("truncation at offset %d/%d was NOT detected", cut, len(orig))
				}
				if !errors.Is(err, io.ErrUnexpectedEOF) {
					t.Fatalf("truncation at %d/%d: got %v, want io.ErrUnexpectedEOF", cut, len(orig), err)
				}
			}

			// Test extra trailing byte.
			withExtra := append(append([]byte(nil), orig...), 0x00)
			if err := decodeAnyBlock(withExtra, true); !errors.Is(err, ErrTrailingBytes) {
				t.Fatalf("trailing byte: got %v, want ErrTrailingBytes", err)
			}
		})
	}
}

func TestCorruptionVarintOverflowAndCountMismatch(t *testing.T) {
	// 1. 11 continuation bytes -> ErrVarintOverflow
	overflow11 := []byte{0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x01}
	if _, _, err := DecodeUvarint(overflow11); !errors.Is(err, ErrVarintOverflow) {
		t.Fatalf("11-byte varint: got %v, want ErrVarintOverflow", err)
	}
	// 2. 10th byte with value 2 (exceeds 64 bits) -> ErrVarintOverflow
	overflow10 := []byte{0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x02}
	if _, _, err := DecodeUvarint(overflow10); !errors.Is(err, ErrVarintOverflow) {
		t.Fatalf("10th-byte overflow varint: got %v, want ErrVarintOverflow", err)
	}
	// 3. Truncated varint (continuation bit set on final byte) -> io.ErrUnexpectedEOF
	if _, _, err := DecodeUvarint([]byte{0x80, 0x80}); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("truncated varint: got %v, want io.ErrUnexpectedEOF", err)
	}

	// 4. Count mismatch even with recomputed valid CRC32C (simulates malicious/corrupt producer).
	blocks := buildSampleBlocks(t)
	for name, orig := range blocks {
		t.Run("count_mismatch_"+name, func(t *testing.T) {
			blk, err := ParseBlock(orig)
			if err != nil {
				t.Fatal(err)
			}
			// Inflated count (way larger than payload can hold).
			inflated := FrameBlock(blk.Header.Codec, blk.Header.Count+1000, blk.Header.MinTS, blk.Header.MaxTS, blk.Payload)
			if err := decodeAnyBlock(inflated, true); err == nil {
				t.Fatalf("inflated count was not detected")
			}
			// Deflated count (leaves unconsumed payload bytes).
			if blk.Header.Count > 2 {
				deflated := FrameBlock(blk.Header.Codec, 1, blk.Header.MinTS, blk.Header.MaxTS, blk.Payload)
				if err := decodeAnyBlock(deflated, true); err == nil {
					t.Fatalf("deflated count was not detected")
				}
			}
			// Huge absurd count (1 billion) must NOT cause OOM or panic.
			absurd := FrameBlock(blk.Header.Codec, 1_000_000_000, blk.Header.MinTS, blk.Header.MaxTS, blk.Payload)
			if err := decodeAnyBlock(absurd, true); err == nil {
				t.Fatalf("absurd count was not detected")
			}
		})
	}

	// 5. Payload-level bit flips with CRC bypassed (ParseBlockUnchecked) must NEVER panic.
	rng := rand.New(rand.NewSource(777))
	for name, orig := range blocks {
		t.Run("unchecked_no_panic_"+name, func(t *testing.T) {
			payloadLen := len(orig) - HeaderSize
			for trial := 0; trial < 50 && payloadLen > 0; trial++ {
				corrupted := append([]byte(nil), orig...)
				// Flip 1..3 random bytes in payload.
				flips := 1 + rng.Intn(3)
				for f := 0; f < flips; f++ {
					corrupted[HeaderSize+rng.Intn(payloadLen)] ^= byte(1 << uint(rng.Intn(8)))
				}
				// Must not panic (error may or may not occur if payload happens to remain syntactically valid).
				_ = decodeAnyBlock(corrupted, false)
			}
		})
	}

	// 6. Verify corrupt Gorilla XOR window (sigBits + leading > 64) is rejected cleanly.
	// First float (64 bits) + bit 1 (non-zero) + bit 1 (new window) + leading=31 (5 bits) + sigBits-1=63 (6 bits) -> 31+64=95 > 64.
	badXOR := make([]byte, 16)
	binary.BigEndian.PutUint64(badXOR[0:8], 0x3ff0000000000000)
	badXOR[8] = 0b11_11111_1 // ctrl=11, leading=31, top bit of sigBits-1=1
	badXOR[9] = 0b11111_000  // rest of sigBits-1 = 63
	if _, err := DecodeGorillaXOR(badXOR, 2); !errors.Is(err, ErrCorruptPayload) {
		t.Fatalf("corrupt XOR window: got %v, want ErrCorruptPayload", err)
	}
}
