package tscompress

import "errors"

var (
	// ErrInvalidMagic indicates the block header does not start with "TSCB".
	ErrInvalidMagic = errors.New("tscompress: invalid block magic")
	// ErrUnsupportedVersion indicates an unknown block format version.
	ErrUnsupportedVersion = errors.New("tscompress: unsupported block version")
	// ErrUnknownCodec indicates an unrecognized codec ID in the block header.
	ErrUnknownCodec = errors.New("tscompress: unknown codec id")
	// ErrCodecMismatch indicates a decoder was opened with a block of a different codec.
	ErrCodecMismatch = errors.New("tscompress: codec mismatch")
	// ErrChecksumMismatch indicates CRC32C verification failed.
	ErrChecksumMismatch = errors.New("tscompress: crc32c checksum mismatch")
	// ErrCorruptHeader indicates invalid header metadata (flags, timestamp bounds, etc.).
	ErrCorruptHeader = errors.New("tscompress: corrupt block header")
	// ErrCorruptPayload indicates malformed codec data inside a block payload.
	ErrCorruptPayload = errors.New("tscompress: corrupt payload")
	// ErrTrailingBytes indicates extra unconsumed bytes after a block or payload.
	ErrTrailingBytes = errors.New("tscompress: trailing bytes")
	// ErrCountMismatch indicates decoded sample count does not match header count.
	ErrCountMismatch = errors.New("tscompress: decoded count mismatch")
	// ErrVarintOverflow indicates a LEB128 varint exceeded 64 bits.
	ErrVarintOverflow = errors.New("tscompress: varint overflow")
)
