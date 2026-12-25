package tscompress

import (
	"encoding/binary"
	"io"
	"sort"
)

// Iterator is the generic streaming decoder contract that unpacks values one by one
// without materializing the full column in memory.
type Iterator[T any] interface {
	Next() bool
	Value() T
	Err() error
}

// SeekableIterator extends Iterator with timestamp-based positioning.
type SeekableIterator[T any] interface {
	Iterator[T]
	Seek(targetTS int64) bool
}

// -----------------------------------------------------------------------------
// 1. Streaming Timestamp Iterator (CodecDoDTimestamp)
// -----------------------------------------------------------------------------

// TimestampIterator streams int64 timestamps from a framed CodecDoDTimestamp block.
type TimestampIterator struct {
	header       BlockHeader
	dec          dodDecoder
	hasCurrent   bool
	decodedCount int
}

// NewTimestampIterator validates a framed CodecDoDTimestamp block and returns a streaming iterator.
func NewTimestampIterator(raw []byte) (*TimestampIterator, error) {
	blk, err := ParseBlock(raw)
	if err != nil {
		return nil, err
	}
	return NewTimestampIteratorFromBlock(blk)
}

// NewTimestampIteratorFromBlock initializes a streaming iterator from an already parsed Block.
func NewTimestampIteratorFromBlock(blk Block) (*TimestampIterator, error) {
	if blk.Header.Codec != CodecDoDTimestamp {
		return nil, ErrCodecMismatch
	}
	it := &TimestampIterator{
		header: blk.Header,
		dec:    newDoDDecoder(blk.Payload, blk.Header.Count),
	}
	return it, nil
}

// Header returns the block header metadata.
func (it *TimestampIterator) Header() BlockHeader { return it.header }

// Reset rewinds the iterator to the beginning of the block without heap allocations.
func (it *TimestampIterator) Reset() {
	it.dec.reset()
	it.hasCurrent = false
	it.decodedCount = 0
}

// DecodedCount returns the number of points decoded since initialization or last Reset/Seek.
func (it *TimestampIterator) DecodedCount() int { return it.decodedCount }

// Next advances to the next timestamp in the block.
func (it *TimestampIterator) Next() bool {
	if !it.dec.next() {
		it.hasCurrent = false
		return false
	}
	it.hasCurrent = true
	it.decodedCount++
	return true
}

// Value returns the current timestamp. Valid only after Next() or Seek() returned true.
func (it *TimestampIterator) Value() int64 { return it.dec.curTS }

// Err returns the first decoding or integrity error encountered, if any.
func (it *TimestampIterator) Err() error { return it.dec.err }

// Seek positions the iterator at the first timestamp >= targetTS.
// Fast-skips the entire block when targetTS > header.MaxTS.
// If the iterator is already past targetTS, it rewinds to the start of the block and scans forward.
func (it *TimestampIterator) Seek(targetTS int64) bool {
	if it.dec.err != nil || it.header.Count == 0 {
		it.hasCurrent = false
		return false
	}
	if targetTS > it.header.MaxTS {
		it.hasCurrent = false
		return false
	}
	if it.hasCurrent && it.dec.curTS >= targetTS {
		// If already at or past targetTS, rewind only when strictly past so we find the first >= targetTS.
		if it.dec.curTS == targetTS {
			return true
		}
		it.Reset()
	} else if !it.hasCurrent && it.dec.pos > 0 {
		it.Reset()
	}

	for it.Next() {
		if it.dec.curTS >= targetTS {
			return true
		}
	}
	return false
}

// -----------------------------------------------------------------------------
// 2. Streaming Float64 Iterator (CodecGorillaXOR)
// -----------------------------------------------------------------------------

// FloatIterator streams float64 values from a framed CodecGorillaXOR block.
type FloatIterator struct {
	header BlockHeader
	dec    xorDecoder
}

// NewFloatIterator validates a framed CodecGorillaXOR block and returns a streaming iterator.
func NewFloatIterator(raw []byte) (*FloatIterator, error) {
	blk, err := ParseBlock(raw)
	if err != nil {
		return nil, err
	}
	return NewFloatIteratorFromBlock(blk)
}

// NewFloatIteratorFromBlock initializes a streaming float iterator from an already parsed Block.
func NewFloatIteratorFromBlock(blk Block) (*FloatIterator, error) {
	if blk.Header.Codec != CodecGorillaXOR {
		return nil, ErrCodecMismatch
	}
	return &FloatIterator{
		header: blk.Header,
		dec:    newXORDecoder(blk.Payload, blk.Header.Count),
	}, nil
}

// Header returns the block header metadata.
func (it *FloatIterator) Header() BlockHeader { return it.header }

// Reset rewinds the iterator to the beginning of the block without allocations.
func (it *FloatIterator) Reset() { it.dec.reset() }

// Next advances to the next float64 value.
func (it *FloatIterator) Next() bool { return it.dec.next() }

// Value returns the current float64 value.
func (it *FloatIterator) Value() float64 { return it.dec.curVal }

// Err returns any decoding error encountered.
func (it *FloatIterator) Err() error { return it.dec.err }

// -----------------------------------------------------------------------------
// 3. Streaming Paired (Timestamp, Float64) Iterator (CodecPairTSValue)
// -----------------------------------------------------------------------------

// SampleIterator streams (TS, Value) pairs from a framed CodecPairTSValue block
// with lockstep DoD + Gorilla XOR decoding and block-level Seek(targetTS).
type SampleIterator struct {
	header       BlockHeader
	tsDec        dodDecoder
	valDec       xorDecoder
	hasCurrent   bool
	decodedCount int
	err          error
}

// NewSampleIterator validates a framed CodecPairTSValue block and returns a streaming iterator.
func NewSampleIterator(raw []byte) (*SampleIterator, error) {
	blk, err := ParseBlock(raw)
	if err != nil {
		return nil, err
	}
	return NewSampleIteratorFromBlock(blk)
}

// NewSampleIteratorFromBlock initializes a SampleIterator from a parsed Block.
func NewSampleIteratorFromBlock(blk Block) (*SampleIterator, error) {
	it := &SampleIterator{}
	if err := it.resetBlock(blk); err != nil {
		return nil, err
	}
	return it, nil
}

func (it *SampleIterator) resetBlock(blk Block) error {
	if blk.Header.Codec != CodecPairTSValue {
		return ErrCodecMismatch
	}
	it.header = blk.Header
	it.hasCurrent = false
	it.decodedCount = 0
	it.err = nil

	if blk.Header.Count == 0 {
		it.tsDec = newDoDDecoder(nil, 0)
		it.valDec = newXORDecoder(nil, 0)
		return nil
	}
	if len(blk.Payload) < 4 {
		return io.ErrUnexpectedEOF
	}
	tsLen := binary.LittleEndian.Uint32(blk.Payload[0:4])
	if uint64(tsLen) > uint64(len(blk.Payload)-4) {
		return io.ErrUnexpectedEOF
	}
	tsPayload := blk.Payload[4 : 4+tsLen]
	valPayload := blk.Payload[4+tsLen:]
	it.tsDec = newDoDDecoder(tsPayload, blk.Header.Count)
	it.valDec = newXORDecoder(valPayload, blk.Header.Count)
	return nil
}

// Header returns the block header metadata.
func (it *SampleIterator) Header() BlockHeader { return it.header }

// Reset rewinds to the start of the current block without allocations.
func (it *SampleIterator) Reset() {
	it.tsDec.reset()
	it.valDec.reset()
	it.hasCurrent = false
	it.decodedCount = 0
	it.err = nil
}

// DecodedCount returns how many samples have been decoded since Reset/open.
func (it *SampleIterator) DecodedCount() int { return it.decodedCount }

// Next decodes the next (TS, Value) sample in lockstep.
func (it *SampleIterator) Next() bool {
	if it.err != nil {
		return false
	}
	okTS := it.tsDec.next()
	okVal := it.valDec.next()
	if it.tsDec.err != nil {
		it.err = it.tsDec.err
		it.hasCurrent = false
		return false
	}
	if it.valDec.err != nil {
		it.err = it.valDec.err
		it.hasCurrent = false
		return false
	}
	if okTS != okVal {
		it.err = ErrCountMismatch
		it.hasCurrent = false
		return false
	}
	if !okTS {
		it.hasCurrent = false
		return false
	}
	it.hasCurrent = true
	it.decodedCount++
	return true
}

// Value returns the current (TS, Value) sample.
func (it *SampleIterator) Value() Sample {
	return Sample{
		TS:    it.tsDec.curTS,
		Value: it.valDec.curVal,
	}
}

// Err returns the first error encountered during iteration.
func (it *SampleIterator) Err() error { return it.err }

// Seek positions the iterator at the first sample with TS >= targetTS inside this block.
// Returns false immediately (decoding 0 samples) if targetTS > header.MaxTS.
func (it *SampleIterator) Seek(targetTS int64) bool {
	if it.err != nil || it.header.Count == 0 {
		it.hasCurrent = false
		return false
	}
	if targetTS > it.header.MaxTS {
		it.hasCurrent = false
		return false
	}
	if it.hasCurrent {
		if it.tsDec.curTS == targetTS {
			return true
		}
		if it.tsDec.curTS > targetTS {
			it.Reset()
		}
	} else if it.tsDec.pos > 0 {
		it.Reset()
	}

	for it.Next() {
		if it.tsDec.curTS >= targetTS {
			return true
		}
	}
	return false
}

// -----------------------------------------------------------------------------
// 4. Multi-Block SeriesReader with O(log(N/B)) block skip + intra-block Seek
// -----------------------------------------------------------------------------

// SeriesReader streams and seeks across an ordered sequence of CodecPairTSValue blocks.
type SeriesReader struct {
	blocks          []Block
	blockIdx        int
	curIter         SampleIterator
	active          bool
	err             error
	lastSeekDecoded int
}

// NewSeriesReader parses and verifies all block headers/checksums upfront without
// decompressing any sample payloads.
func NewSeriesReader(rawBlocks [][]byte) (*SeriesReader, error) {
	blocks := make([]Block, 0, len(rawBlocks))
	for _, raw := range rawBlocks {
		blk, err := ParseBlock(raw)
		if err != nil {
			return nil, err
		}
		if blk.Header.Codec != CodecPairTSValue {
			return nil, ErrCodecMismatch
		}
		if blk.Header.Count > 0 {
			blocks = append(blocks, blk)
		}
	}
	return &SeriesReader{
		blocks:   blocks,
		blockIdx: -1,
	}, nil
}

// LastSeekDecoded returns the number of samples decoded during the most recent Seek call.
func (sr *SeriesReader) LastSeekDecoded() int { return sr.lastSeekDecoded }

// Err returns any decoding error encountered.
func (sr *SeriesReader) Err() error { return sr.err }

// Value returns the current sample.
func (sr *SeriesReader) Value() Sample { return sr.curIter.Value() }

// Next advances sequentially across block boundaries.
func (sr *SeriesReader) Next() bool {
	if sr.err != nil {
		return false
	}
	for {
		if sr.active {
			if sr.curIter.Next() {
				return true
			}
			if err := sr.curIter.Err(); err != nil {
				sr.err = err
				sr.active = false
				return false
			}
			sr.active = false
		}
		sr.blockIdx++
		if sr.blockIdx >= len(sr.blocks) {
			return false
		}
		if err := sr.curIter.resetBlock(sr.blocks[sr.blockIdx]); err != nil {
			sr.err = err
			return false
		}
		sr.active = true
	}
}

// Seek locates the first block with MaxTS >= targetTS via binary search over block headers
// and linearly decodes inside only that block until TS >= targetTS.
// It assumes timestamps are sorted. On out-of-order data it returns the first point in storage order
// with TS >= targetTS, which may be a different point even if targetTS itself is stored.
func (sr *SeriesReader) Seek(targetTS int64) bool {
	sr.lastSeekDecoded = 0
	if sr.err != nil || len(sr.blocks) == 0 {
		return false
	}

	idx := sort.Search(len(sr.blocks), func(i int) bool {
		return sr.blocks[i].Header.MaxTS >= targetTS
	})
	if idx >= len(sr.blocks) {
		sr.blockIdx = len(sr.blocks)
		sr.active = false
		return false
	}

	for ; idx < len(sr.blocks); idx++ {
		sr.blockIdx = idx
		if err := sr.curIter.resetBlock(sr.blocks[idx]); err != nil {
			sr.err = err
			sr.active = false
			return false
		}
		sr.active = true
		found := sr.curIter.Seek(targetTS)
		sr.lastSeekDecoded += sr.curIter.DecodedCount()
		if err := sr.curIter.Err(); err != nil {
			sr.err = err
			sr.active = false
			return false
		}
		if found {
			return true
		}
		sr.active = false
	}
	return false
}

// -----------------------------------------------------------------------------
// 5. Streaming Column Iterators (Uint64, Int64, String)
// -----------------------------------------------------------------------------

// Uint64Iterator streams uint64 values from a framed CodecVarintUint64 block.
type Uint64Iterator struct {
	header  BlockHeader
	payload []byte
	off     int
	pos     uint32
	cur     uint64
	err     error
}

// NewUint64Iterator validates a CodecVarintUint64 block and returns a streaming iterator.
func NewUint64Iterator(raw []byte) (*Uint64Iterator, error) {
	blk, err := ParseBlock(raw)
	if err != nil {
		return nil, err
	}
	return NewUint64IteratorFromBlock(blk)
}

// NewUint64IteratorFromBlock initializes a Uint64Iterator from a parsed Block.
func NewUint64IteratorFromBlock(blk Block) (*Uint64Iterator, error) {
	if blk.Header.Codec != CodecVarintUint64 {
		return nil, ErrCodecMismatch
	}
	return &Uint64Iterator{
		header:  blk.Header,
		payload: blk.Payload,
	}, nil
}

// Reset rewinds to the start of the block without allocations.
func (it *Uint64Iterator) Reset() {
	it.off = 0
	it.pos = 0
	it.cur = 0
	it.err = nil
}

// Next decodes the next uint64 varint.
func (it *Uint64Iterator) Next() bool {
	if it.err != nil {
		return false
	}
	if it.pos >= it.header.Count {
		if it.off != len(it.payload) {
			it.err = ErrCountMismatch
		}
		return false
	}
	v, n, err := DecodeUvarint(it.payload[it.off:])
	if err != nil {
		it.err = err
		return false
	}
	it.off += n
	it.cur = v
	it.pos++
	if it.pos == it.header.Count && it.off != len(it.payload) {
		it.err = ErrCountMismatch
		return false
	}
	return true
}

// Value returns the current uint64 value.
func (it *Uint64Iterator) Value() uint64 { return it.cur }

// Err returns the first error encountered.
func (it *Uint64Iterator) Err() error { return it.err }

// Int64Iterator streams int64 values from CodecVarintZigZagInt64, CodecDeltaZigZagInt64,
// CodecRLEInt64, or CodecDoDTimestamp blocks without full-slice allocation.
type Int64Iterator struct {
	header  BlockHeader
	payload []byte
	off     int
	pos     uint32
	cur     int64
	runRem  uint64
	dod     dodDecoder
	err     error
}

// NewInt64Iterator validates an int64-encoded block and returns a streaming iterator.
func NewInt64Iterator(raw []byte) (*Int64Iterator, error) {
	blk, err := ParseBlock(raw)
	if err != nil {
		return nil, err
	}
	return NewInt64IteratorFromBlock(blk)
}

// NewInt64IteratorFromBlock initializes an Int64Iterator from a parsed Block.
func NewInt64IteratorFromBlock(blk Block) (*Int64Iterator, error) {
	switch blk.Header.Codec {
	case CodecVarintZigZagInt64, CodecDeltaZigZagInt64, CodecRLEInt64, CodecDoDTimestamp:
	default:
		return nil, ErrCodecMismatch
	}
	it := &Int64Iterator{
		header:  blk.Header,
		payload: blk.Payload,
	}
	if blk.Header.Codec == CodecDoDTimestamp {
		it.dod = newDoDDecoder(blk.Payload, blk.Header.Count)
	}
	return it, nil
}

// Reset rewinds to the start of the block without allocations.
func (it *Int64Iterator) Reset() {
	it.off = 0
	it.pos = 0
	it.cur = 0
	it.runRem = 0
	it.err = nil
	if it.header.Codec == CodecDoDTimestamp {
		it.dod.reset()
	}
}

// Next advances to the next int64 value in the block.
func (it *Int64Iterator) Next() bool {
	if it.err != nil {
		return false
	}
	if it.header.Codec == CodecDoDTimestamp {
		ok := it.dod.next()
		it.cur = it.dod.curTS
		it.err = it.dod.err
		return ok
	}

	if it.pos >= it.header.Count {
		if it.off != len(it.payload) || it.runRem != 0 {
			it.err = ErrCountMismatch
		}
		return false
	}

	switch it.header.Codec {
	case CodecVarintZigZagInt64:
		u, n, err := DecodeUvarint(it.payload[it.off:])
		if err != nil {
			it.err = err
			return false
		}
		it.off += n
		it.cur = ZigZagDecode(u)
		it.pos++
		if it.pos == it.header.Count && it.off != len(it.payload) {
			it.err = ErrCountMismatch
			return false
		}
		return true

	case CodecDeltaZigZagInt64:
		u, n, err := DecodeUvarint(it.payload[it.off:])
		if err != nil {
			it.err = err
			return false
		}
		it.off += n
		d := ZigZagDecode(u)
		if it.pos == 0 {
			it.cur = d
		} else {
			it.cur = int64(uint64(it.cur) + uint64(d))
		}
		it.pos++
		if it.pos == it.header.Count && it.off != len(it.payload) {
			it.err = ErrCountMismatch
			return false
		}
		return true

	case CodecRLEInt64:
		if it.runRem == 0 {
			u, n1, err := DecodeUvarint(it.payload[it.off:])
			if err != nil {
				it.err = err
				return false
			}
			it.off += n1
			run, n2, err := DecodeUvarint(it.payload[it.off:])
			if err != nil {
				it.err = err
				return false
			}
			it.off += n2
			if run == 0 {
				it.err = ErrCorruptPayload
				return false
			}
			if run > uint64(it.header.Count-it.pos) {
				it.err = ErrCountMismatch
				return false
			}
			it.cur = ZigZagDecode(u)
			it.runRem = run
		}
		it.runRem--
		it.pos++
		if it.pos == it.header.Count && (it.off != len(it.payload) || it.runRem != 0) {
			it.err = ErrCountMismatch
			return false
		}
		return true
	}

	it.err = ErrUnknownCodec
	return false
}

// Value returns the current int64 value.
func (it *Int64Iterator) Value() int64 { return it.cur }

// Err returns the first error encountered.
func (it *Int64Iterator) Err() error { return it.err }

// StringIterator streams string values from CodecRLEString, CodecDictString, or
// CodecDictRLEString blocks without allocating the full output string slice.
type StringIterator struct {
	header     BlockHeader
	payload    []byte
	dict       []string
	codesStart int
	off        int
	pos        uint32
	cur        string
	runRem     uint64
	err        error
}

// NewStringIterator validates a string-encoded block and returns a streaming iterator.
func NewStringIterator(raw []byte) (*StringIterator, error) {
	blk, err := ParseBlock(raw)
	if err != nil {
		return nil, err
	}
	return NewStringIteratorFromBlock(blk)
}

// NewStringIteratorFromBlock initializes a StringIterator from a parsed Block.
func NewStringIteratorFromBlock(blk Block) (*StringIterator, error) {
	switch blk.Header.Codec {
	case CodecRLEString, CodecDictString, CodecDictRLEString:
	default:
		return nil, ErrCodecMismatch
	}
	it := &StringIterator{
		header:  blk.Header,
		payload: blk.Payload,
	}
	if blk.Header.Count > 0 && (blk.Header.Codec == CodecDictString || blk.Header.Codec == CodecDictRLEString) {
		dict, off, err := decodeDictionaryTable(blk.Payload)
		if err != nil {
			return nil, err
		}
		if len(dict) == 0 {
			return nil, ErrCorruptPayload
		}
		it.dict = dict
		it.codesStart = off
		it.off = off
	}
	return it, nil
}

// Reset rewinds to the start of the block without re-decoding the dictionary.
func (it *StringIterator) Reset() {
	it.off = it.codesStart
	it.pos = 0
	it.cur = ""
	it.runRem = 0
	it.err = nil
}

// Next advances to the next string in the block.
func (it *StringIterator) Next() bool {
	if it.err != nil {
		return false
	}
	if it.pos >= it.header.Count {
		if it.off != len(it.payload) || it.runRem != 0 {
			it.err = ErrCountMismatch
		}
		return false
	}

	switch it.header.Codec {
	case CodecRLEString:
		if it.runRem == 0 {
			sLen, n1, err := DecodeUvarint(it.payload[it.off:])
			if err != nil {
				it.err = err
				return false
			}
			it.off += n1
			if sLen > uint64(len(it.payload)-it.off) {
				it.err = io.ErrUnexpectedEOF
				return false
			}
			s := string(it.payload[it.off : it.off+int(sLen)])
			it.off += int(sLen)
			run, n2, err := DecodeUvarint(it.payload[it.off:])
			if err != nil {
				it.err = err
				return false
			}
			it.off += n2
			if run == 0 {
				it.err = ErrCorruptPayload
				return false
			}
			if run > uint64(it.header.Count-it.pos) {
				it.err = ErrCountMismatch
				return false
			}
			it.cur = s
			it.runRem = run
		}
		it.runRem--
		it.pos++
		if it.pos == it.header.Count && (it.off != len(it.payload) || it.runRem != 0) {
			it.err = ErrCountMismatch
			return false
		}
		return true

	case CodecDictString:
		code, n, err := DecodeUvarint(it.payload[it.off:])
		if err != nil {
			it.err = err
			return false
		}
		it.off += n
		if code >= uint64(len(it.dict)) {
			it.err = ErrCorruptPayload
			return false
		}
		it.cur = it.dict[code]
		it.pos++
		if it.pos == it.header.Count && it.off != len(it.payload) {
			it.err = ErrCountMismatch
			return false
		}
		return true

	case CodecDictRLEString:
		if it.runRem == 0 {
			code, n1, err := DecodeUvarint(it.payload[it.off:])
			if err != nil {
				it.err = err
				return false
			}
			it.off += n1
			if code >= uint64(len(it.dict)) {
				it.err = ErrCorruptPayload
				return false
			}
			run, n2, err := DecodeUvarint(it.payload[it.off:])
			if err != nil {
				it.err = err
				return false
			}
			it.off += n2
			if run == 0 {
				it.err = ErrCorruptPayload
				return false
			}
			if run > uint64(it.header.Count-it.pos) {
				it.err = ErrCountMismatch
				return false
			}
			it.cur = it.dict[code]
			it.runRem = run
		}
		it.runRem--
		it.pos++
		if it.pos == it.header.Count && (it.off != len(it.payload) || it.runRem != 0) {
			it.err = ErrCountMismatch
			return false
		}
		return true
	}

	it.err = ErrUnknownCodec
	return false
}

// Value returns the current string value.
func (it *StringIterator) Value() string { return it.cur }

// Err returns the first error encountered.
func (it *StringIterator) Err() error { return it.err }
