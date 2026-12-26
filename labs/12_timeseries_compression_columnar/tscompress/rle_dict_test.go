package tscompress

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"
)

// The round-trip test in codecs_test.go reads strings back through StringIterator, which has its
// own decoding code. The tests in this file pin the wire format of the string codecs and check
// the whole-slice decoders: DecodeRLEString, DecodeDictString and DecodeDictRLEString.

func TestRLEStringGoldenBytes(t *testing.T) {
	long := strings.Repeat("x", 128)
	for _, tc := range []struct {
		name string
		vals []string
		want []byte
	}{
		{"no rows", nil, nil},
		// Each run is stored as: string length, string bytes, number of repeats.
		{"two runs", []string{"a", "a", "b"}, []byte{0x01, 'a', 0x02, 0x01, 'b', 0x01}},
		{"a value that returns starts a new run", []string{"a", "b", "a"},
			[]byte{0x01, 'a', 0x01, 0x01, 'b', 0x01, 0x01, 'a', 0x01}},
		// An empty string has no bytes of its own, only a zero length.
		{"empty strings", []string{"", "", "a"}, []byte{0x00, 0x02, 0x01, 'a', 0x01}},
		{"length counts bytes, not characters", []string{"é", "a", "é"},
			[]byte{0x02, 0xc3, 0xa9, 0x01, 0x01, 'a', 0x01, 0x02, 0xc3, 0xa9, 0x01}},
		// Lengths and repeats are varints, so both grow to two bytes at 128.
		{"2-byte length", []string{long}, slices.Concat([]byte{0x80, 0x01}, []byte(long), []byte{0x01})},
		{"2-byte repeat count", slices.Repeat([]string{"a"}, 300), []byte{0x01, 'a', 0xac, 0x02}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkSliceCodec(t, EncodeRLEString, DecodeRLEString, tc.vals, tc.want)
		})
	}
}

func TestDictStringGoldenBytes(t *testing.T) {
	// 129 different strings: the last one gets ID 128, the first ID that needs two bytes.
	manyVals := make([]string, 129)
	manyTable := []byte{0x81, 0x01}
	for i := range manyVals {
		manyVals[i] = fmt.Sprintf("%03d", i)
		manyTable = append(append(manyTable, 0x03), manyVals[i]...)
	}
	var manyIDs, manyRuns []byte
	for i := byte(0); i < 128; i++ {
		manyIDs = append(manyIDs, i)
		manyRuns = append(manyRuns, i, 0x01)
	}
	manyIDs = append(manyIDs, 0x80, 0x01)
	manyRuns = append(manyRuns, 0x80, 0x01, 0x01)

	// Both codecs write the same table (number of entries, then length and bytes of each entry)
	// and differ only in what follows it: one ID per row, or (ID, repeats) pairs.
	for _, tc := range []struct {
		name  string
		vals  []string
		table []byte
		ids   []byte
		runs  []byte
	}{
		{"no rows", nil, nil, nil, nil},
		{"a returning value reuses its ID", []string{"a", "a", "b", "a"},
			[]byte{0x02, 0x01, 'a', 0x01, 'b'},
			[]byte{0x00, 0x00, 0x01, 0x00},
			[]byte{0x00, 0x02, 0x01, 0x01, 0x00, 0x01}},
		{"IDs follow first appearance, not sort order", []string{"b", "a"},
			[]byte{0x02, 0x01, 'b', 0x01, 'a'},
			[]byte{0x00, 0x01},
			[]byte{0x00, 0x01, 0x01, 0x01}},
		{"empty string is a regular entry", []string{"", "é", ""},
			[]byte{0x02, 0x00, 0x02, 0xc3, 0xa9},
			[]byte{0x00, 0x01, 0x00},
			[]byte{0x00, 0x01, 0x01, 0x01, 0x00, 0x01}},
		{"2-byte repeat count", slices.Repeat([]string{"a"}, 300),
			[]byte{0x01, 0x01, 'a'},
			make([]byte, 300),
			[]byte{0x00, 0xac, 0x02}},
		{"2-byte ID", manyVals, manyTable, manyIDs, manyRuns},
	} {
		t.Run("dict/"+tc.name, func(t *testing.T) {
			checkSliceCodec(t, EncodeDictString, DecodeDictString, tc.vals, slices.Concat(tc.table, tc.ids))
		})
		t.Run("dict_rle/"+tc.name, func(t *testing.T) {
			checkSliceCodec(t, EncodeDictRLEString, DecodeDictRLEString, tc.vals, slices.Concat(tc.table, tc.runs))
		})
	}
}

// decodeErrorCase is a damaged payload and the error a decoder must report for it.
type decodeErrorCase struct {
	name    string
	payload []byte
	count   uint32
	want    error
}

func checkDecodeErrors[T any](t *testing.T, decode func([]byte, uint32) ([]T, error), cases []decodeErrorCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := decode(tc.payload, tc.count)
			if !errors.Is(err, tc.want) {
				t.Fatalf("decode(% x, count=%d) error = %v, want %v", tc.payload, tc.count, err, tc.want)
			}
			if got != nil {
				t.Fatalf("decode(% x, count=%d) returned %v along with an error", tc.payload, tc.count, got)
			}
		})
	}
}

func TestRLEStringDecodeErrors(t *testing.T) {
	aTwice := []byte{0x01, 'a', 0x02}
	checkDecodeErrors(t, DecodeRLEString, []decodeErrorCase{
		{"zero count with leftover bytes", aTwice, 0, ErrCountMismatch},
		{"empty payload", nil, 1, io.ErrUnexpectedEOF},
		{"length is cut off", []byte{0x80}, 1, io.ErrUnexpectedEOF},
		{"string is cut off", []byte{0x03, 'a', 'b'}, 1, io.ErrUnexpectedEOF},
		{"repeat count is missing", []byte{0x01, 'a'}, 1, io.ErrUnexpectedEOF},
		{"repeat count is cut off", []byte{0x01, 'a', 0x80}, 1, io.ErrUnexpectedEOF},
		{"huge length", nineThen(0xff, 0x01), 1, io.ErrUnexpectedEOF},
		{"length overflows", nineThen(0x80, 0x02), 1, ErrVarintOverflow},
		{"repeat count overflows", append([]byte{0x01, 'a'}, nineThen(0x80, 0x02)...), 1, ErrVarintOverflow},
		{"zero repeats", []byte{0x01, 'a', 0x00}, 1, ErrCorruptPayload},
		// The other run already gives the right total, so only the zero itself is wrong.
		{"zero repeats after a full run", append(slices.Clone(aTwice), 0x01, 'b', 0x00), 2, ErrCorruptPayload},
		{"more rows than count", aTwice, 1, ErrCountMismatch},
		{"fewer rows than count", aTwice, 3, ErrCountMismatch},
		// 2 + MaxUint64 + 1 wraps around to exactly 2.
		{"repeats wrap around to count",
			slices.Concat(aTwice, []byte{0x01, 'b'}, nineThen(0xff, 0x01), []byte{0x01, 'c', 0x01}), 2, ErrCountMismatch},
	})
}

func TestDictStringDecodeErrors(t *testing.T) {
	// Damage in the table is reported the same way by both codecs.
	tableCases := []decodeErrorCase{
		{"empty payload", nil, 1, io.ErrUnexpectedEOF},
		{"table size is cut off", []byte{0x80}, 1, io.ErrUnexpectedEOF},
		{"table size overflows", nineThen(0x80, 0x02), 1, ErrVarintOverflow},
		{"huge table size", nineThen(0xff, 0x01), 1, io.ErrUnexpectedEOF},
		{"table has no entries", []byte{0x00}, 1, ErrCorruptPayload},
		{"second entry is missing", []byte{0x02, 0x01, 'a'}, 1, io.ErrUnexpectedEOF},
		{"entry length is cut off", []byte{0x01, 0x80}, 1, io.ErrUnexpectedEOF},
		{"entry string is cut off", []byte{0x01, 0x03, 'a', 'b'}, 1, io.ErrUnexpectedEOF},
	}

	// A table with the single entry "a", followed by the given bytes.
	afterTable := func(b ...byte) []byte { return append([]byte{0x01, 0x01, 'a'}, b...) }

	t.Run("dict", func(t *testing.T) {
		checkDecodeErrors(t, DecodeDictString, tableCases)
		checkDecodeErrors(t, DecodeDictString, []decodeErrorCase{
			{"zero count with leftover bytes", afterTable(0x00), 0, ErrCountMismatch},
			{"no IDs", afterTable(), 1, io.ErrUnexpectedEOF},
			{"ID is cut off", afterTable(0x00, 0x80), 2, io.ErrUnexpectedEOF},
			{"ID overflows", afterTable(nineThen(0x80, 0x02)...), 1, ErrVarintOverflow},
			{"ID is one past the table", afterTable(0x01), 1, ErrCorruptPayload},
			{"more rows than count", afterTable(0x00, 0x00), 1, ErrCountMismatch},
			// Every row takes at least one byte, so missing rows look like a cut-off payload.
			{"fewer rows than count", afterTable(0x00, 0x00), 3, io.ErrUnexpectedEOF},
		})
	})
	t.Run("dict_rle", func(t *testing.T) {
		checkDecodeErrors(t, DecodeDictRLEString, tableCases)
		checkDecodeErrors(t, DecodeDictRLEString, []decodeErrorCase{
			{"zero count with leftover bytes", afterTable(0x00, 0x01), 0, ErrCountMismatch},
			{"no runs", afterTable(), 1, ErrCountMismatch},
			{"ID is cut off", afterTable(0x80), 1, io.ErrUnexpectedEOF},
			{"ID is one past the table", afterTable(0x01, 0x01), 1, ErrCorruptPayload},
			{"repeat count is missing", afterTable(0x00), 1, io.ErrUnexpectedEOF},
			{"repeat count is cut off", afterTable(0x00, 0x80), 1, io.ErrUnexpectedEOF},
			{"repeat count overflows", afterTable(append([]byte{0x00}, nineThen(0x80, 0x02)...)...), 1, ErrVarintOverflow},
			{"zero repeats", afterTable(0x00, 0x00), 1, ErrCorruptPayload},
			{"zero repeats after a full run", afterTable(0x00, 0x02, 0x00, 0x00), 2, ErrCorruptPayload},
			{"more rows than count", afterTable(0x00, 0x02), 1, ErrCountMismatch},
			{"fewer rows than count", afterTable(0x00, 0x02), 3, ErrCountMismatch},
			// 2 + MaxUint64 + 1 wraps around to exactly 2.
			{"repeats wrap around to count",
				afterTable(slices.Concat([]byte{0x00, 0x02, 0x00}, nineThen(0xff, 0x01), []byte{0x00, 0x01})...), 2, ErrCountMismatch},
		})
	})
}
