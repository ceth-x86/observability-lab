package tscompress

import (
	"testing"
)

// FuzzParseAndStreamBlock ensures arbitrary corrupted or adversarial byte sequences
// never trigger panics, OOMs, or infinite loops in block framing or streaming decoders.
func FuzzParseAndStreamBlock(f *testing.F) {
	// Seed with valid blocks across codecs.
	ts := []int64{1000, 16000, 31000, 46000}
	vals := []float64{1.0, 1.5, 2.0, 2.5}
	strs := []string{"prod", "prod", "staging", "prod"}

	if b, _, err := EncodeTimestampBlock(ts); err == nil {
		f.Add(b)
	}
	if b, _, err := EncodeFloatBlock(vals, ts[0], ts[len(ts)-1]); err == nil {
		f.Add(b)
	}
	if b, _, _, err := EncodePairBlock(ts, vals); err == nil {
		f.Add(b)
	}
	f.Add(EncodeUint64Block([]uint64{0, 1, 128, 99999}, 0, 10))
	f.Add(EncodeInt64VarintBlock([]int64{-5, 0, 5, 100}, 0, 10))
	f.Add(EncodeInt64DeltaBlock([]int64{10, 20, 30, 40}, 0, 10))
	f.Add(EncodeInt64RLEBlock([]int64{7, 7, 7, 8}, 0, 10))
	f.Add(EncodeStringRLEBlock(strs, 0, 10))
	f.Add(EncodeStringDictBlock(strs, 0, 10))
	f.Add(EncodeStringDictRLEBlock(strs, 0, 10))
	f.Add([]byte{})
	f.Add([]byte("TSCB"))

	f.Fuzz(func(t *testing.T, data []byte) {
		// Path 1: normal strict CRC verification.
		_ = decodeAnyBlock(data, true)

		// Path 2: bypass CRC so the fuzzer deeply exercises every streaming codec decoder.
		if blk, err := ParseBlockUnchecked(data); err == nil {
			// Cap decoded iterations in fuzz harness only if a valid tiny RLE block claims huge count
			// (the codecs already validate run bounds, so capping count avoids burning fuzz CPU on 4B-run RLE).
			if blk.Header.Count <= 100_000 {
				_ = decodeAnyBlock(data, false)
			}
		}
	})
}

// FuzzDecodeRawCodecs directly fuzzes every raw codec decoder (bypassing CRC framing)
// to verify bounds checking, varint overflow handling, and absence of panics or hangs.
func FuzzDecodeRawCodecs(f *testing.F) {
	f.Add([]byte{0x00, 0x01, 0x80, 0xff}, uint32(4))
	f.Add([]byte{0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x01}, uint32(1))
	f.Add([]byte{}, uint32(0))
	f.Add([]byte{0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x00}, uint32(2))

	f.Fuzz(func(t *testing.T, payload []byte, count uint32) {
		// Limit count to prevent fuzzing from legitimately expanding a 4-byte RLE run of 2^32 items.
		if count > 50_000 {
			count = count % 50_001
		}

		_, _, _ = DecodeUvarint(payload)
		_, _ = DecodeDoDTimestamps(payload, count)
		_, _ = DecodeGorillaXOR(payload, count)
		_, _ = DecodeVarintUint64(payload, count)
		_, _ = DecodeVarintZigZagInt64(payload, count)
		_, _ = DecodeDeltaZigZagInt64(payload, count)
		_, _ = DecodeRLEInt64(payload, count)
		_, _ = DecodeRLEString(payload, count)
		_, _ = DecodeDictString(payload, count)
		_, _ = DecodeDictRLEString(payload, count)
	})
}
