package tscompress

import (
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
)

const (
	// BlockVersion is the current binary block framing version.
	// Version 2 widened the DoD buckets from 7/9/12 to 14/17/20 bits; version 1 blocks are rejected
	// because the old payload would decode to wrong timestamps.
	BlockVersion uint8 = 2
	// HeaderSize is the fixed size in bytes of the block header.
	// Layout (little-endian):
	//   [0:4]   Magic      = "TSCB"
	//   [4]     Version    = 2
	//   [5]     CodecID    (uint8)
	//   [6:8]   Flags      (uint16, 0 in v2)
	//   [8:12]  Count      (uint32)
	//   [12:20] MinTS      (int64)
	//   [20:28] MaxTS      (int64)
	//   [28:32] PayloadLen (uint32)
	//   [32:36] CRC32C     (uint32, Castagnoli over header[0:32] || payload)
	HeaderSize = 36
)

// BlockMagic identifies a valid tscompress binary block.
var BlockMagic = [4]byte{'T', 'S', 'C', 'B'}

var castagnoliTable = crc32.MakeTable(crc32.Castagnoli)

// CodecID identifies the encoding algorithm stored in a block payload.
type CodecID uint8

const (
	CodecDoDTimestamp      CodecID = 1
	CodecGorillaXOR        CodecID = 2
	CodecVarintUint64      CodecID = 3
	CodecVarintZigZagInt64 CodecID = 4
	CodecDeltaZigZagInt64  CodecID = 5
	CodecRLEInt64          CodecID = 6
	CodecRLEString         CodecID = 7
	CodecDictString        CodecID = 8
	CodecDictRLEString     CodecID = 9
	CodecPairTSValue       CodecID = 10
)

// IsValid returns true if c is a known codec identifier.
func (c CodecID) IsValid() bool {
	return c >= CodecDoDTimestamp && c <= CodecPairTSValue
}

// String returns a human-readable codec name.
func (c CodecID) String() string {
	switch c {
	case CodecDoDTimestamp:
		return "gorilla-dod-ts"
	case CodecGorillaXOR:
		return "gorilla-xor-f64"
	case CodecVarintUint64:
		return "varint-u64"
	case CodecVarintZigZagInt64:
		return "varint-zigzag-i64"
	case CodecDeltaZigZagInt64:
		return "delta-zigzag-i64"
	case CodecRLEInt64:
		return "rle-i64"
	case CodecRLEString:
		return "rle-string"
	case CodecDictString:
		return "dict-string"
	case CodecDictRLEString:
		return "dict-rle-string"
	case CodecPairTSValue:
		return "pair-dod-xor"
	default:
		return fmt.Sprintf("unknown(%d)", uint8(c))
	}
}

// BlockHeader holds the fixed-size metadata preceding every compressed payload.
type BlockHeader struct {
	Magic      [4]byte
	Version    uint8
	Codec      CodecID
	Flags      uint16
	Count      uint32
	MinTS      int64
	MaxTS      int64
	PayloadLen uint32
	CRC32C     uint32
}

// Block is a parsed, zero-copy view over a framed binary block.
type Block struct {
	Header  BlockHeader
	Payload []byte
}

// Sample represents a single (timestamp, float64 value) time-series point.
type Sample struct {
	TS    int64
	Value float64
}

// FrameBlock wraps payload in a 36-byte header with a Castagnoli CRC32C checksum
// covering header bytes [0:32] and the full payload.
func FrameBlock(codec CodecID, count uint32, minTS, maxTS int64, payload []byte) []byte {
	out := make([]byte, HeaderSize+len(payload))
	copy(out[0:4], BlockMagic[:])
	out[4] = BlockVersion
	out[5] = byte(codec)
	binary.LittleEndian.PutUint16(out[6:8], 0)
	binary.LittleEndian.PutUint32(out[8:12], count)
	binary.LittleEndian.PutUint64(out[12:20], uint64(minTS))
	binary.LittleEndian.PutUint64(out[20:28], uint64(maxTS))
	binary.LittleEndian.PutUint32(out[28:32], uint32(len(payload)))
	copy(out[HeaderSize:], payload)

	crc := crc32.Update(0, castagnoliTable, out[0:32])
	crc = crc32.Update(crc, castagnoliTable, out[HeaderSize:])
	binary.LittleEndian.PutUint32(out[32:36], crc)
	return out
}

// ParseBlock validates block framing, header fields, payload length, and CRC32C checksum.
func ParseBlock(raw []byte) (Block, error) {
	return parseBlock(raw, true)
}

// ParseBlockUnchecked parses and validates header framing without verifying CRC32C.
// Intended for corruption-resilience tests verifying payload decoders do not panic
// even if storage checksums are absent or bypassed.
func ParseBlockUnchecked(raw []byte) (Block, error) {
	return parseBlock(raw, false)
}

func parseBlock(raw []byte, verifyCRC bool) (Block, error) {
	if len(raw) < HeaderSize {
		return Block{}, io.ErrUnexpectedEOF
	}

	var h BlockHeader
	copy(h.Magic[:], raw[0:4])
	if h.Magic != BlockMagic {
		return Block{}, ErrInvalidMagic
	}
	h.Version = raw[4]
	if h.Version != BlockVersion {
		return Block{}, ErrUnsupportedVersion
	}
	h.Codec = CodecID(raw[5])
	if !h.Codec.IsValid() {
		return Block{}, ErrUnknownCodec
	}
	h.Flags = binary.LittleEndian.Uint16(raw[6:8])
	if h.Flags != 0 {
		return Block{}, ErrCorruptHeader
	}
	h.Count = binary.LittleEndian.Uint32(raw[8:12])
	h.MinTS = int64(binary.LittleEndian.Uint64(raw[12:20]))
	h.MaxTS = int64(binary.LittleEndian.Uint64(raw[20:28]))
	h.PayloadLen = binary.LittleEndian.Uint32(raw[28:32])
	h.CRC32C = binary.LittleEndian.Uint32(raw[32:36])

	payloadAvail := len(raw) - HeaderSize
	if uint64(payloadAvail) < uint64(h.PayloadLen) {
		return Block{}, io.ErrUnexpectedEOF
	}
	if uint64(payloadAvail) > uint64(h.PayloadLen) {
		return Block{}, ErrTrailingBytes
	}

	payload := raw[HeaderSize:]
	if verifyCRC {
		crc := crc32.Update(0, castagnoliTable, raw[0:32])
		crc = crc32.Update(crc, castagnoliTable, payload)
		if crc != h.CRC32C {
			return Block{}, ErrChecksumMismatch
		}
	}

	if h.Count == 0 && h.PayloadLen != 0 {
		return Block{}, ErrCountMismatch
	}
	if h.Count > 0 && h.MinTS > h.MaxTS {
		return Block{}, ErrCorruptHeader
	}

	return Block{
		Header:  h,
		Payload: payload,
	}, nil
}

func minMaxInt64(vals []int64) (int64, int64) {
	if len(vals) == 0 {
		return 0, 0
	}
	minV, maxV := vals[0], vals[0]
	for _, v := range vals[1:] {
		if v < minV {
			minV = v
		}
		if v > maxV {
			maxV = v
		}
	}
	return minV, maxV
}

// EncodeTimestampBlock encodes int64 timestamps into a framed CodecDoDTimestamp block.
func EncodeTimestampBlock(ts []int64) ([]byte, DoDStats, error) {
	payload, stats, err := EncodeDoDTimestamps(ts)
	if err != nil {
		return nil, stats, err
	}
	minTS, maxTS := minMaxInt64(ts)
	return FrameBlock(CodecDoDTimestamp, uint32(len(ts)), minTS, maxTS, payload), stats, nil
}

// EncodeFloatBlock encodes float64 values into a framed CodecGorillaXOR block.
func EncodeFloatBlock(vals []float64, minTS, maxTS int64) ([]byte, XORStats, error) {
	payload, stats, err := EncodeGorillaXOR(vals)
	if err != nil {
		return nil, stats, err
	}
	return FrameBlock(CodecGorillaXOR, uint32(len(vals)), minTS, maxTS, payload), stats, nil
}

// EncodePairBlock encodes aligned (timestamps, values) into a single CodecPairTSValue block.
// Payload layout: [4-byte tsPayloadLen LE][tsPayload][valPayload] (empty when count == 0).
func EncodePairBlock(ts []int64, vals []float64) ([]byte, DoDStats, XORStats, error) {
	if len(ts) != len(vals) {
		return nil, DoDStats{}, XORStats{}, errors.New("tscompress: timestamp and value lengths differ")
	}
	if len(ts) == 0 {
		return FrameBlock(CodecPairTSValue, 0, 0, 0, nil), DoDStats{}, XORStats{}, nil
	}

	tsPayload, dodStats, err := EncodeDoDTimestamps(ts)
	if err != nil {
		return nil, dodStats, XORStats{}, err
	}
	valPayload, xorStats, err := EncodeGorillaXOR(vals)
	if err != nil {
		return nil, dodStats, xorStats, err
	}

	payload := make([]byte, 4+len(tsPayload)+len(valPayload))
	binary.LittleEndian.PutUint32(payload[0:4], uint32(len(tsPayload)))
	copy(payload[4:4+len(tsPayload)], tsPayload)
	copy(payload[4+len(tsPayload):], valPayload)

	minTS, maxTS := minMaxInt64(ts)
	return FrameBlock(CodecPairTSValue, uint32(len(ts)), minTS, maxTS, payload), dodStats, xorStats, nil
}

// EncodeSeriesBlocks splits a series into fixed-size CodecPairTSValue blocks and aggregates stats.
func EncodeSeriesBlocks(ts []int64, vals []float64, blockSize int) ([][]byte, DoDStats, XORStats, error) {
	if len(ts) != len(vals) {
		return nil, DoDStats{}, XORStats{}, errors.New("tscompress: timestamp and value lengths differ")
	}
	if blockSize <= 0 {
		return nil, DoDStats{}, XORStats{}, errors.New("tscompress: blockSize must be > 0")
	}
	if len(ts) == 0 {
		return nil, DoDStats{}, XORStats{}, nil
	}

	numBlocks := (len(ts) + blockSize - 1) / blockSize
	blocks := make([][]byte, 0, numBlocks)
	var totalDoD DoDStats
	var totalXOR XORStats

	for start := 0; start < len(ts); start += blockSize {
		end := start + blockSize
		if end > len(ts) {
			end = len(ts)
		}
		blk, dStats, xStats, err := EncodePairBlock(ts[start:end], vals[start:end])
		if err != nil {
			return nil, totalDoD, totalXOR, err
		}
		blocks = append(blocks, blk)

		totalDoD.Samples += dStats.Samples
		totalDoD.ZeroDoD += dStats.ZeroDoD
		totalDoD.Bucket14Bit += dStats.Bucket14Bit
		totalDoD.Bucket17Bit += dStats.Bucket17Bit
		totalDoD.Bucket20Bit += dStats.Bucket20Bit
		totalDoD.Bucket64Bit += dStats.Bucket64Bit
		totalDoD.TotalBits += dStats.TotalBits

		totalXOR.Samples += xStats.Samples
		totalXOR.ZeroXOR += xStats.ZeroXOR
		totalXOR.ReusedWindow += xStats.ReusedWindow
		totalXOR.NewWindow += xStats.NewWindow
		totalXOR.WideXOR += xStats.WideXOR
		totalXOR.FullOrNear64XOR += xStats.FullOrNear64XOR
		totalXOR.TotalBits += xStats.TotalBits
	}
	return blocks, totalDoD, totalXOR, nil
}

// EncodeUint64Block encodes uint64 values into a framed CodecVarintUint64 block.
func EncodeUint64Block(vals []uint64, minTS, maxTS int64) []byte {
	payload := EncodeVarintUint64(vals)
	return FrameBlock(CodecVarintUint64, uint32(len(vals)), minTS, maxTS, payload)
}

// EncodeInt64VarintBlock encodes int64 values into a framed CodecVarintZigZagInt64 block.
func EncodeInt64VarintBlock(vals []int64, minTS, maxTS int64) []byte {
	payload := EncodeVarintZigZagInt64(vals)
	return FrameBlock(CodecVarintZigZagInt64, uint32(len(vals)), minTS, maxTS, payload)
}

// EncodeInt64DeltaBlock encodes int64 values into a framed CodecDeltaZigZagInt64 block.
func EncodeInt64DeltaBlock(vals []int64, minTS, maxTS int64) []byte {
	payload := EncodeDeltaZigZagInt64(vals)
	return FrameBlock(CodecDeltaZigZagInt64, uint32(len(vals)), minTS, maxTS, payload)
}

// EncodeInt64RLEBlock encodes int64 values into a framed CodecRLEInt64 block.
func EncodeInt64RLEBlock(vals []int64, minTS, maxTS int64) []byte {
	payload := EncodeRLEInt64(vals)
	return FrameBlock(CodecRLEInt64, uint32(len(vals)), minTS, maxTS, payload)
}

// EncodeStringRLEBlock encodes strings into a framed CodecRLEString block.
func EncodeStringRLEBlock(vals []string, minTS, maxTS int64) []byte {
	payload := EncodeRLEString(vals)
	return FrameBlock(CodecRLEString, uint32(len(vals)), minTS, maxTS, payload)
}

// EncodeStringDictBlock encodes strings into a framed CodecDictString block.
func EncodeStringDictBlock(vals []string, minTS, maxTS int64) []byte {
	payload := EncodeDictString(vals)
	return FrameBlock(CodecDictString, uint32(len(vals)), minTS, maxTS, payload)
}

// EncodeStringDictRLEBlock encodes strings into a framed CodecDictRLEString block.
func EncodeStringDictRLEBlock(vals []string, minTS, maxTS int64) []byte {
	payload := EncodeDictRLEString(vals)
	return FrameBlock(CodecDictRLEString, uint32(len(vals)), minTS, maxTS, payload)
}
