package tscompress

import (
	"io"
	"math"
	"math/bits"

	"12_timeseries_compression_columnar/bitstream"
)

// XORStats tracks Gorilla float64 XOR encoding behavior for diagnostics and failure analysis.
type XORStats struct {
	Samples         int
	ZeroXOR         int // prefix 0 (1 bit): identical bit pattern
	ReusedWindow    int // prefix 10: fits inside previous leading/trailing window
	NewWindow       int // prefix 11: required emitting new 5+6 bit window header
	WideXOR         int // XOR meaningful payload >= 48 bits (high mantissa entropy)
	FullOrNear64XOR int // XOR meaningful payload >= 56 bits (essentially uncompressible)
	TotalBits       int
}

const noPrevWindow uint8 = 0xFF

// EncodeGorillaXOR encodes float64 values using Gorilla XOR compression.
// Values are encoded via raw IEEE-754 bit patterns, preserving -0.0, +0.0,
// quiet/signaling NaN payloads, and ±Inf bit-for-bit.
func EncodeGorillaXOR(vals []float64) ([]byte, XORStats, error) {
	var stats XORStats
	stats.Samples = len(vals)
	if len(vals) == 0 {
		return nil, stats, nil
	}

	bw := bitstream.NewWriter(len(vals)*2 + 16)
	prevBits := math.Float64bits(vals[0])
	if err := bw.WriteBits(prevBits, 64); err != nil {
		return nil, stats, err
	}

	prevLeading := noPrevWindow
	prevTrailing := uint8(0)

	for i := 1; i < len(vals); i++ {
		curBits := math.Float64bits(vals[i])
		xor := curBits ^ prevBits
		if xor == 0 {
			bw.WriteBit(0)
			stats.ZeroXOR++
			continue
		}

		bw.WriteBit(1)
		leading := uint8(bits.LeadingZeros64(xor))
		if leading > 31 {
			leading = 31 // Gorilla uses 5 bits for leading zeros (0..31)
		}
		trailing := uint8(bits.TrailingZeros64(xor))

		var sigBits uint8
		if prevLeading != noPrevWindow && leading >= prevLeading && trailing >= prevTrailing {
			// Fits within previous meaningful-bits window (prefix 10).
			bw.WriteBit(0)
			sigBits = 64 - prevLeading - prevTrailing
			if err := bw.WriteBits(xor>>prevTrailing, sigBits); err != nil {
				return nil, stats, err
			}
			stats.ReusedWindow++
		} else {
			// Emit new window (prefix 11 + 5-bit leading + 6-bit (sigBits-1) + payload).
			bw.WriteBit(1)
			sigBits = 64 - leading - trailing
			if err := bw.WriteBits(uint64(leading), 5); err != nil {
				return nil, stats, err
			}
			if err := bw.WriteBits(uint64(sigBits-1), 6); err != nil {
				return nil, stats, err
			}
			if err := bw.WriteBits(xor>>trailing, sigBits); err != nil {
				return nil, stats, err
			}
			prevLeading = leading
			prevTrailing = trailing
			stats.NewWindow++
		}

		if sigBits >= 48 {
			stats.WideXOR++
		}
		if sigBits >= 56 {
			stats.FullOrNear64XOR++
		}
		prevBits = curBits
	}

	stats.TotalBits = bw.BitsWritten()
	return bw.Flush(), stats, nil
}

// xorDecoder is a stateful streaming Gorilla XOR decoder.
type xorDecoder struct {
	br           bitstream.BitReader
	payload      []byte
	count        uint32
	pos          uint32
	prevBits     uint64
	prevLeading  uint8
	prevTrailing uint8
	curVal       float64
	err          error
}

func newXORDecoder(payload []byte, count uint32) xorDecoder {
	d := xorDecoder{
		payload:     payload,
		count:       count,
		prevLeading: noPrevWindow,
	}
	d.br.Reset(payload)
	return d
}

func (d *xorDecoder) reset() {
	d.br.Reset(d.payload)
	d.pos = 0
	d.prevBits = 0
	d.prevLeading = noPrevWindow
	d.prevTrailing = 0
	d.curVal = 0
	d.err = nil
}

func (d *xorDecoder) next() bool {
	if d.err != nil {
		return false
	}
	if d.pos >= d.count {
		if !d.br.CheckZeroPadding() {
			d.err = ErrCountMismatch
		}
		return false
	}

	if d.pos == 0 {
		v, err := d.br.ReadBits(64)
		if err != nil {
			d.err = err
			return false
		}
		d.prevBits = v
		d.curVal = math.Float64frombits(v)
		d.pos++
		if d.pos == d.count && !d.br.CheckZeroPadding() {
			d.err = ErrCountMismatch
			return false
		}
		return true
	}

	b, err := d.br.ReadBit()
	if err != nil {
		d.err = err
		return false
	}
	if b == 0 {
		// Unchanged value (XOR == 0).
		d.curVal = math.Float64frombits(d.prevBits)
		d.pos++
		if d.pos == d.count && !d.br.CheckZeroPadding() {
			d.err = ErrCountMismatch
			return false
		}
		return true
	}

	ctrl, err := d.br.ReadBit()
	if err != nil {
		d.err = err
		return false
	}
	var sigBits uint8
	if ctrl == 0 {
		// Reuse previous window.
		if d.prevLeading == noPrevWindow {
			d.err = ErrCorruptPayload
			return false
		}
		if int(d.prevLeading)+int(d.prevTrailing) >= 64 {
			d.err = ErrCorruptPayload
			return false
		}
		sigBits = 64 - d.prevLeading - d.prevTrailing
	} else {
		// New window: 5-bit leading + 6-bit (sigBits-1).
		l, err := d.br.ReadBits(5)
		if err != nil {
			d.err = err
			return false
		}
		sMinus1, err := d.br.ReadBits(6)
		if err != nil {
			d.err = err
			return false
		}
		leading := uint8(l)
		sigBits = uint8(sMinus1) + 1 // 1..64
		if uint16(leading)+uint16(sigBits) > 64 {
			d.err = ErrCorruptPayload
			return false
		}
		d.prevLeading = leading
		d.prevTrailing = 64 - leading - sigBits
	}

	meaningful, err := d.br.ReadBits(sigBits)
	if err != nil {
		d.err = err
		return false
	}
	d.prevBits ^= meaningful << d.prevTrailing
	d.curVal = math.Float64frombits(d.prevBits)
	d.pos++
	if d.pos == d.count && !d.br.CheckZeroPadding() {
		d.err = ErrCountMismatch
		return false
	}
	return true
}

// DecodeGorillaXOR decodes count float64 values from a raw Gorilla XOR payload.
func DecodeGorillaXOR(payload []byte, count uint32) ([]float64, error) {
	if count == 0 {
		if len(payload) != 0 {
			return nil, ErrCountMismatch
		}
		return nil, nil
	}
	// Minimum bits: 64 for first value + 1 bit per subsequent value.
	minBits := uint64(64) + uint64(count-1)
	if uint64(len(payload))*8 < minBits {
		return nil, io.ErrUnexpectedEOF
	}

	dec := newXORDecoder(payload, count)
	out := make([]float64, 0, count)
	for dec.next() {
		out = append(out, dec.curVal)
	}
	if dec.err != nil {
		return nil, dec.err
	}
	if uint32(len(out)) != count {
		return nil, ErrCountMismatch
	}
	return out, nil
}
