package tscompress

import "io"

// EncodeRLEInt64 encodes an int64 column as a sequence of (ZigZag(value), run_length) varint pairs.
func EncodeRLEInt64(vals []int64) []byte {
	if len(vals) == 0 {
		return nil
	}
	buf := make([]byte, 0, len(vals))
	cur := vals[0]
	run := uint64(1)
	for i := 1; i < len(vals); i++ {
		if vals[i] == cur {
			run++
			continue
		}
		buf = AppendUvarint(buf, ZigZagEncode(cur))
		buf = AppendUvarint(buf, run)
		cur = vals[i]
		run = 1
	}
	buf = AppendUvarint(buf, ZigZagEncode(cur))
	buf = AppendUvarint(buf, run)
	return buf
}

// DecodeRLEInt64 decodes count int64 values from an RLE payload.
func DecodeRLEInt64(payload []byte, count uint32) ([]int64, error) {
	if count == 0 {
		if len(payload) != 0 {
			return nil, ErrCountMismatch
		}
		return nil, nil
	}
	if len(payload) == 0 {
		return nil, io.ErrUnexpectedEOF
	}

	// Validate total run length first before allocating large slices on untrusted input.
	var total uint64
	off := 0
	for off < len(payload) {
		_, n1, err := DecodeUvarint(payload[off:])
		if err != nil {
			return nil, err
		}
		off += n1
		run, n2, err := DecodeUvarint(payload[off:])
		if err != nil {
			return nil, err
		}
		off += n2
		if run == 0 {
			return nil, ErrCorruptPayload
		}
		if run > uint64(count)-total {
			return nil, ErrCountMismatch
		}
		total += run
	}
	if total != uint64(count) {
		return nil, ErrCountMismatch
	}

	out := make([]int64, 0, count)
	off = 0
	for off < len(payload) {
		u, n1, _ := DecodeUvarint(payload[off:])
		off += n1
		run, n2, _ := DecodeUvarint(payload[off:])
		off += n2
		v := ZigZagDecode(u)
		for r := uint64(0); r < run; r++ {
			out = append(out, v)
		}
	}
	return out, nil
}

// EncodeRLEString encodes a string column as (len(s), bytes(s), run_length) tuples.
func EncodeRLEString(vals []string) []byte {
	if len(vals) == 0 {
		return nil
	}
	buf := make([]byte, 0, len(vals)*4)
	cur := vals[0]
	run := uint64(1)
	for i := 1; i < len(vals); i++ {
		if vals[i] == cur {
			run++
			continue
		}
		buf = AppendUvarint(buf, uint64(len(cur)))
		buf = append(buf, cur...)
		buf = AppendUvarint(buf, run)
		cur = vals[i]
		run = 1
	}
	buf = AppendUvarint(buf, uint64(len(cur)))
	buf = append(buf, cur...)
	buf = AppendUvarint(buf, run)
	return buf
}

// DecodeRLEString decodes count strings from an RLE string payload.
func DecodeRLEString(payload []byte, count uint32) ([]string, error) {
	if count == 0 {
		if len(payload) != 0 {
			return nil, ErrCountMismatch
		}
		return nil, nil
	}
	if len(payload) == 0 {
		return nil, io.ErrUnexpectedEOF
	}

	// Pass 1: validate structure and exact total run length before allocating output.
	var total uint64
	off := 0
	for off < len(payload) {
		sLen, n1, err := DecodeUvarint(payload[off:])
		if err != nil {
			return nil, err
		}
		off += n1
		if sLen > uint64(len(payload)-off) {
			return nil, io.ErrUnexpectedEOF
		}
		off += int(sLen)
		run, n2, err := DecodeUvarint(payload[off:])
		if err != nil {
			return nil, err
		}
		off += n2
		if run == 0 {
			return nil, ErrCorruptPayload
		}
		if run > uint64(count)-total {
			return nil, ErrCountMismatch
		}
		total += run
	}
	if total != uint64(count) {
		return nil, ErrCountMismatch
	}

	out := make([]string, 0, count)
	off = 0
	for off < len(payload) {
		sLen, n1, _ := DecodeUvarint(payload[off:])
		off += n1
		s := string(payload[off : off+int(sLen)])
		off += int(sLen)
		run, n2, _ := DecodeUvarint(payload[off:])
		off += n2
		for r := uint64(0); r < run; r++ {
			out = append(out, s)
		}
	}
	return out, nil
}
