package tscompress

import "io"

// Dictionary encoding payload layout:
//   dictLen: uvarint (number of unique strings in dictionary)
//   for each entry i in 0..dictLen-1:
//     strLen: uvarint
//     strBytes: [strLen]byte
//   codesPayload:
//     - CodecDictString:    count uvarint dictionary IDs
//     - CodecDictRLEString: sequence of (code uvarint, run_length uvarint) pairs

// EncodeDictString encodes a string column using a unique string dictionary + dense varint codes.
func EncodeDictString(vals []string) []byte {
	return encodeDict(vals, false)
}

// EncodeDictRLEString encodes a string column using a unique string dictionary + RLE-compressed codes.
func EncodeDictRLEString(vals []string) []byte {
	return encodeDict(vals, true)
}

func encodeDict(vals []string, useRLE bool) []byte {
	if len(vals) == 0 {
		return nil
	}

	dict := make([]string, 0, 16)
	index := make(map[string]uint64, 16)
	codes := make([]uint64, len(vals))
	for i, s := range vals {
		id, ok := index[s]
		if !ok {
			id = uint64(len(dict))
			dict = append(dict, s)
			index[s] = id
		}
		codes[i] = id
	}

	buf := make([]byte, 0, len(vals)+len(dict)*8)
	buf = AppendUvarint(buf, uint64(len(dict)))
	for _, s := range dict {
		buf = AppendUvarint(buf, uint64(len(s)))
		buf = append(buf, s...)
	}

	if !useRLE {
		for _, c := range codes {
			buf = AppendUvarint(buf, c)
		}
		return buf
	}

	// RLE over dictionary codes: (code, run_length) uvarint pairs.
	cur := codes[0]
	run := uint64(1)
	for i := 1; i < len(codes); i++ {
		if codes[i] == cur {
			run++
			continue
		}
		buf = AppendUvarint(buf, cur)
		buf = AppendUvarint(buf, run)
		cur = codes[i]
		run = 1
	}
	buf = AppendUvarint(buf, cur)
	buf = AppendUvarint(buf, run)
	return buf
}

func decodeDictionaryTable(payload []byte) ([]string, int, error) {
	dictLen, n, err := DecodeUvarint(payload)
	if err != nil {
		return nil, 0, err
	}
	off := n
	// Each dictionary entry requires at least 1 byte (the length varint).
	if dictLen > uint64(len(payload)-off) {
		return nil, 0, io.ErrUnexpectedEOF
	}
	dict := make([]string, 0, int(dictLen))
	for i := uint64(0); i < dictLen; i++ {
		sLen, nLen, err := DecodeUvarint(payload[off:])
		if err != nil {
			return nil, 0, err
		}
		off += nLen
		if sLen > uint64(len(payload)-off) {
			return nil, 0, io.ErrUnexpectedEOF
		}
		dict = append(dict, string(payload[off:off+int(sLen)]))
		off += int(sLen)
	}
	return dict, off, nil
}

// DecodeDictString decodes count strings from a CodecDictString payload.
func DecodeDictString(payload []byte, count uint32) ([]string, error) {
	if count == 0 {
		if len(payload) != 0 {
			return nil, ErrCountMismatch
		}
		return nil, nil
	}
	dict, off, err := decodeDictionaryTable(payload)
	if err != nil {
		return nil, err
	}
	if len(dict) == 0 {
		return nil, ErrCorruptPayload
	}
	if uint64(len(payload)-off) < uint64(count) {
		return nil, io.ErrUnexpectedEOF
	}

	out := make([]string, 0, count)
	for i := uint32(0); i < count; i++ {
		code, n, err := DecodeUvarint(payload[off:])
		if err != nil {
			return nil, err
		}
		off += n
		if code >= uint64(len(dict)) {
			return nil, ErrCorruptPayload
		}
		out = append(out, dict[code])
	}
	if off != len(payload) {
		return nil, ErrCountMismatch
	}
	return out, nil
}

// DecodeDictRLEString decodes count strings from a CodecDictRLEString payload.
func DecodeDictRLEString(payload []byte, count uint32) ([]string, error) {
	if count == 0 {
		if len(payload) != 0 {
			return nil, ErrCountMismatch
		}
		return nil, nil
	}
	dict, off, err := decodeDictionaryTable(payload)
	if err != nil {
		return nil, err
	}
	if len(dict) == 0 {
		return nil, ErrCorruptPayload
	}

	// Pass 1: validate runs and total count before allocating output slice.
	codesStart := off
	var total uint64
	for off < len(payload) {
		code, n1, err := DecodeUvarint(payload[off:])
		if err != nil {
			return nil, err
		}
		off += n1
		if code >= uint64(len(dict)) {
			return nil, ErrCorruptPayload
		}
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
	off = codesStart
	for off < len(payload) {
		code, n1, _ := DecodeUvarint(payload[off:])
		off += n1
		run, n2, _ := DecodeUvarint(payload[off:])
		off += n2
		s := dict[code]
		for r := uint64(0); r < run; r++ {
			out = append(out, s)
		}
	}
	return out, nil
}
