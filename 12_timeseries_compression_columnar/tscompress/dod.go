package tscompress

import (
	"io"

	"12_timeseries_compression_columnar/bitstream"
)

// DoDStats tracks prefix bucket usage during Gorilla Delta-of-Delta encoding.
type DoDStats struct {
	Samples     int
	ZeroDoD     int // prefix 0 (1 bit)
	Bucket7Bit  int // prefix 10 + 7 bits [-63, 64]
	Bucket9Bit  int // prefix 110 + 9 bits [-255, 256]
	Bucket12Bit int // prefix 1110 + 12 bits [-2047, 2048]
	Bucket64Bit int // prefix 1111 + 64 bits (fallback)
	TotalBits   int
}

// EncodeDoDTimestamps encodes a slice of int64 timestamps using Gorilla Delta-of-Delta.
// Modular 64-bit arithmetic is used so every int64 sequence (including negative deltas
// and math.MinInt64/math.MaxInt64 transitions) round-trips losslessly.
func EncodeDoDTimestamps(ts []int64) ([]byte, DoDStats, error) {
	var stats DoDStats
	stats.Samples = len(ts)
	if len(ts) == 0 {
		return nil, stats, nil
	}

	bw := bitstream.NewWriter(len(ts) + 16)
	if err := bw.WriteBits(uint64(ts[0]), 64); err != nil {
		return nil, stats, err
	}
	if len(ts) == 1 {
		stats.TotalBits = bw.BitsWritten()
		return bw.Flush(), stats, nil
	}

	prevDelta := int64(uint64(ts[1]) - uint64(ts[0]))
	if err := bw.WriteBits(uint64(prevDelta), 64); err != nil {
		return nil, stats, err
	}
	prevTS := ts[1]

	for i := 2; i < len(ts); i++ {
		delta := int64(uint64(ts[i]) - uint64(prevTS))
		dod := int64(uint64(delta) - uint64(prevDelta))
		switch {
		case dod == 0:
			bw.WriteBit(0)
			stats.ZeroDoD++
		case dod >= -63 && dod <= 64:
			if err := bw.WriteBits(0b10, 2); err != nil {
				return nil, stats, err
			}
			if err := bw.WriteBits(uint64(dod+63), 7); err != nil {
				return nil, stats, err
			}
			stats.Bucket7Bit++
		case dod >= -255 && dod <= 256:
			if err := bw.WriteBits(0b110, 3); err != nil {
				return nil, stats, err
			}
			if err := bw.WriteBits(uint64(dod+255), 9); err != nil {
				return nil, stats, err
			}
			stats.Bucket9Bit++
		case dod >= -2047 && dod <= 2048:
			if err := bw.WriteBits(0b1110, 4); err != nil {
				return nil, stats, err
			}
			if err := bw.WriteBits(uint64(dod+2047), 12); err != nil {
				return nil, stats, err
			}
			stats.Bucket12Bit++
		default:
			if err := bw.WriteBits(0b1111, 4); err != nil {
				return nil, stats, err
			}
			if err := bw.WriteBits(uint64(dod), 64); err != nil {
				return nil, stats, err
			}
			stats.Bucket64Bit++
		}
		prevDelta = delta
		prevTS = ts[i]
	}

	stats.TotalBits = bw.BitsWritten()
	return bw.Flush(), stats, nil
}

// dodDecoder is a stateful streaming Gorilla Delta-of-Delta decoder.
type dodDecoder struct {
	br        bitstream.BitReader
	payload   []byte
	count     uint32
	pos       uint32
	curTS     int64
	prevDelta int64
	err       error
}

func newDoDDecoder(payload []byte, count uint32) dodDecoder {
	d := dodDecoder{
		payload: payload,
		count:   count,
	}
	d.br.Reset(payload)
	return d
}

func (d *dodDecoder) reset() {
	d.br.Reset(d.payload)
	d.pos = 0
	d.curTS = 0
	d.prevDelta = 0
	d.err = nil
}

func (d *dodDecoder) next() bool {
	if d.err != nil {
		return false
	}
	if d.pos >= d.count {
		// Validate no unexpected trailing bytes or non-zero padding remain.
		if !d.br.CheckZeroPadding() {
			d.err = ErrCountMismatch
		}
		return false
	}

	switch d.pos {
	case 0:
		v, err := d.br.ReadBits(64)
		if err != nil {
			d.err = err
			return false
		}
		d.curTS = int64(v)
	case 1:
		v, err := d.br.ReadBits(64)
		if err != nil {
			d.err = err
			return false
		}
		d.prevDelta = int64(v)
		d.curTS = int64(uint64(d.curTS) + uint64(d.prevDelta))
	default:
		dod, err := readDoD(&d.br)
		if err != nil {
			d.err = err
			return false
		}
		d.prevDelta = int64(uint64(d.prevDelta) + uint64(dod))
		d.curTS = int64(uint64(d.curTS) + uint64(d.prevDelta))
	}

	d.pos++
	if d.pos == d.count && !d.br.CheckZeroPadding() {
		d.err = ErrCountMismatch
		return false
	}
	return true
}

func readDoD(br *bitstream.BitReader) (int64, error) {
	b, err := br.ReadBit()
	if err != nil {
		return 0, err
	}
	if b == 0 {
		return 0, nil
	}

	b, err = br.ReadBit()
	if err != nil {
		return 0, err
	}
	if b == 0 {
		v, err := br.ReadBits(7)
		if err != nil {
			return 0, err
		}
		return int64(v) - 63, nil
	}

	b, err = br.ReadBit()
	if err != nil {
		return 0, err
	}
	if b == 0 {
		v, err := br.ReadBits(9)
		if err != nil {
			return 0, err
		}
		return int64(v) - 255, nil
	}

	b, err = br.ReadBit()
	if err != nil {
		return 0, err
	}
	if b == 0 {
		v, err := br.ReadBits(12)
		if err != nil {
			return 0, err
		}
		return int64(v) - 2047, nil
	}

	v, err := br.ReadBits(64)
	if err != nil {
		return 0, err
	}
	return int64(v), nil
}

// DecodeDoDTimestamps decodes count int64 timestamps from a raw Gorilla DoD payload.
func DecodeDoDTimestamps(payload []byte, count uint32) ([]int64, error) {
	if count == 0 {
		if len(payload) != 0 {
			return nil, ErrCountMismatch
		}
		return nil, nil
	}
	// Minimum bit size check before allocating slice:
	// point 0 needs 64 bits, point 1 needs 64 bits, each subsequent point needs >= 1 bit.
	minBits := uint64(64)
	if count >= 2 {
		minBits = 128 + uint64(count-2)
	}
	if uint64(len(payload))*8 < minBits {
		return nil, io.ErrUnexpectedEOF
	}

	dec := newDoDDecoder(payload, count)
	out := make([]int64, 0, count)
	for dec.next() {
		out = append(out, dec.curTS)
	}
	if dec.err != nil {
		return nil, dec.err
	}
	if uint32(len(out)) != count {
		return nil, ErrCountMismatch
	}
	return out, nil
}
