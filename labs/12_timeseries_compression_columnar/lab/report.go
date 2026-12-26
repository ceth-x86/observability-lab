package lab

import (
	"fmt"
	"io"
	"math/rand"
	"runtime"
	"strings"
	"time"

	"12_timeseries_compression_columnar/tscompress"
)

// BenchmarkRow captures compression, speed, and memory allocation metrics for one (dataset, codec) pair.
type BenchmarkRow struct {
	Dataset            string
	Codec              string
	Samples            int
	Blocks             int
	LogicalBytes       int
	CompressedBytes    int // includes all 36-byte block headers + CRC32C
	LogicalBytesSample float64
	CompressedBitsSamp float64
	CompressionRatio   float64

	EncodeNsPerOp     float64 // ns per sample
	EncodeSamplesSec  float64
	EncodeBytesPerOp  int64 // total B/op per full series encode
	EncodeAllocsPerOp int64

	DecodeNsPerOp     float64 // ns per sample (streaming)
	DecodeSamplesSec  float64
	DecodeBytesPerOp  int64 // total B/op per full streaming decode
	DecodeAllocsPerOp int64
}

// SeekGranularityRow captures the compression vs seek-cost trade-off for a given block size.
type SeekGranularityRow struct {
	BlockSize         int
	Blocks            int
	TotalBytes        int
	HeaderBytes       int
	HeaderOverheadPct float64
	BitsPerSample     float64
	CompressionRatio  float64
	AvgSeekNs         float64
	AvgPointsDecoded  float64
	SeekAllocsPerOp   int64
}

type measureResult struct {
	nsPerRun     float64
	bytesPerRun  int64
	allocsPerRun int64
}

func measureOp(minDuration time.Duration, fn func() error) (measureResult, error) {
	// Warmup run.
	if err := fn(); err != nil {
		return measureResult{}, err
	}
	runtime.GC()

	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)

	start := time.Now()
	runs := 0
	for {
		if err := fn(); err != nil {
			return measureResult{}, err
		}
		runs++
		if runs >= 3 && time.Since(start) >= minDuration {
			break
		}
		if runs >= 200 {
			break
		}
	}
	elapsed := time.Since(start)
	runtime.ReadMemStats(&after)

	totalAlloc := int64(after.TotalAlloc - before.TotalAlloc)
	totalMallocs := int64(after.Mallocs - before.Mallocs)
	return measureResult{
		nsPerRun:     float64(elapsed.Nanoseconds()) / float64(runs),
		bytesPerRun:  totalAlloc / int64(runs),
		allocsPerRun: totalMallocs / int64(runs),
	}, nil
}

func chunkBlocks[T any](data []T, blockSize int, encodeFn func(chunk []T) ([]byte, error)) ([][]byte, int, error) {
	blocks := make([][]byte, 0, (len(data)+blockSize-1)/blockSize)
	totalBytes := 0
	for start := 0; start < len(data); start += blockSize {
		end := start + blockSize
		if end > len(data) {
			end = len(data)
		}
		b, err := encodeFn(data[start:end])
		if err != nil {
			return nil, 0, err
		}
		blocks = append(blocks, b)
		totalBytes += len(b)
	}
	return blocks, totalBytes, nil
}

// RunCompressionMatrix benchmarks all 5 datasets across their applicable codecs using the
// specified block size (headers + CRC32C included in all size metrics).
func RunCompressionMatrix(datasets []Dataset, blockSize int, minBenchDur time.Duration) ([]BenchmarkRow, error) {
	var rows []BenchmarkRow

	addRow := func(dsName, codecName string, samples, logicalBytes int,
		encodeAll func() ([][]byte, int, error),
		decodeAll func(blocks [][]byte) error,
	) error {
		var blocks [][]byte
		var compBytes int

		encRes, err := measureOp(minBenchDur, func() error {
			var e error
			blocks, compBytes, e = encodeAll()
			return e
		})
		if err != nil {
			return err
		}
		decRes, err := measureOp(minBenchDur, func() error {
			return decodeAll(blocks)
		})
		if err != nil {
			return err
		}

		encNsSample := encRes.nsPerRun / float64(samples)
		decNsSample := decRes.nsPerRun / float64(samples)
		rows = append(rows, BenchmarkRow{
			Dataset:            dsName,
			Codec:              codecName,
			Samples:            samples,
			Blocks:             len(blocks),
			LogicalBytes:       logicalBytes,
			CompressedBytes:    compBytes,
			LogicalBytesSample: float64(logicalBytes) / float64(samples),
			CompressedBitsSamp: float64(compBytes*8) / float64(samples),
			CompressionRatio:   float64(logicalBytes) / float64(compBytes),
			EncodeNsPerOp:      encNsSample,
			EncodeSamplesSec:   1e9 / encNsSample,
			EncodeBytesPerOp:   encRes.bytesPerRun,
			EncodeAllocsPerOp:  encRes.allocsPerRun,
			DecodeNsPerOp:      decNsSample,
			DecodeSamplesSec:   1e9 / decNsSample,
			DecodeBytesPerOp:   decRes.bytesPerRun,
			DecodeAllocsPerOp:  decRes.allocsPerRun,
		})
		return nil
	}

	for _, ds := range datasets {
		n := len(ds.Timestamps)

		// A. Paired (Timestamp + Float64) Gorilla DoD + XOR blocks (16 B/sample logical).
		if err := addRow(ds.Name, "pair-dod-xor", n, n*16,
			func() ([][]byte, int, error) {
				blks, _, _, err := tscompress.EncodeSeriesBlocks(ds.Timestamps, ds.Values, blockSize)
				if err != nil {
					return nil, 0, err
				}
				total := 0
				for _, b := range blks {
					total += len(b)
				}
				return blks, total, nil
			},
			func(blocks [][]byte) error {
				sr, err := tscompress.NewSeriesReader(blocks)
				if err != nil {
					return err
				}
				var sink float64
				count := 0
				for sr.Next() {
					sink += sr.Value().Value
					count++
				}
				_ = sink
				if sr.Err() != nil {
					return sr.Err()
				}
				if count != n {
					return fmt.Errorf("decoded %d != %d", count, n)
				}
				return nil
			},
		); err != nil {
			return nil, err
		}

		// B. Timestamps only: Gorilla DoD (8 B/sample logical).
		if err := addRow(ds.Name, "gorilla-dod-ts", n, n*8,
			func() ([][]byte, int, error) {
				return chunkBlocks(ds.Timestamps, blockSize, func(chunk []int64) ([]byte, error) {
					b, _, err := tscompress.EncodeTimestampBlock(chunk)
					return b, err
				})
			},
			func(blocks [][]byte) error {
				count := 0
				var sink int64
				for _, b := range blocks {
					it, err := tscompress.NewTimestampIterator(b)
					if err != nil {
						return err
					}
					for it.Next() {
						sink ^= it.Value()
						count++
					}
					if it.Err() != nil {
						return it.Err()
					}
				}
				_ = sink
				if count != n {
					return fmt.Errorf("decoded %d != %d", count, n)
				}
				return nil
			},
		); err != nil {
			return nil, err
		}

		// C. Float64 values only: Gorilla XOR (8 B/sample logical).
		if err := addRow(ds.Name, "gorilla-xor-f64", n, n*8,
			func() ([][]byte, int, error) {
				return chunkBlocks(ds.Values, blockSize, func(chunk []float64) ([]byte, error) {
					b, _, err := tscompress.EncodeFloatBlock(chunk, 0, int64(len(chunk)))
					return b, err
				})
			},
			func(blocks [][]byte) error {
				count := 0
				var sink float64
				for _, b := range blocks {
					it, err := tscompress.NewFloatIterator(b)
					if err != nil {
						return err
					}
					for it.Next() {
						sink += it.Value()
						count++
					}
					if it.Err() != nil {
						return it.Err()
					}
				}
				_ = sink
				if count != n {
					return fmt.Errorf("decoded %d != %d", count, n)
				}
				return nil
			},
		); err != nil {
			return nil, err
		}

		// D. Integer column codecs where applicable (Delta+ZigZag+Varint and RLE).
		if len(ds.IntValues) == n {
			// Delta + ZigZag + Varint for smooth counters & latency microseconds.
			if ds.Name == "smooth_counters" || ds.Name == "latency_series" {
				if err := addRow(ds.Name, "delta-zigzag-i64", n, n*8,
					func() ([][]byte, int, error) {
						return chunkBlocks(ds.IntValues, blockSize, func(chunk []int64) ([]byte, error) {
							return tscompress.EncodeInt64DeltaBlock(chunk, 0, int64(len(chunk))), nil
						})
					},
					func(blocks [][]byte) error {
						return streamInt64Blocks(blocks, n)
					},
				); err != nil {
					return nil, err
				}
			}

			// Gorilla XOR on the same rounded microseconds the integer codecs get. Comparing them with
			// XOR over the full float64 milliseconds would credit the codec for the rounding.
			if ds.Name == "latency_series" {
				rounded := make([]float64, n)
				for i, v := range ds.IntValues {
					rounded[i] = float64(v)
				}
				if err := addRow(ds.Name, "gorilla-xor-us", n, n*8,
					func() ([][]byte, int, error) {
						return chunkBlocks(rounded, blockSize, func(chunk []float64) ([]byte, error) {
							b, _, err := tscompress.EncodeFloatBlock(chunk, 0, int64(len(chunk)))
							return b, err
						})
					},
					func(blocks [][]byte) error { return streamFloatBlocks(blocks, n) },
				); err != nil {
					return nil, err
				}
			}

			// Varint+ZigZag directly on sparse events / constants / latency.
			if ds.Name == "sparse_events" || ds.Name == "latency_series" {
				if err := addRow(ds.Name, "varint-zigzag-i64", n, n*8,
					func() ([][]byte, int, error) {
						return chunkBlocks(ds.IntValues, blockSize, func(chunk []int64) ([]byte, error) {
							return tscompress.EncodeInt64VarintBlock(chunk, 0, int64(len(chunk))), nil
						})
					},
					func(blocks [][]byte) error {
						return streamInt64Blocks(blocks, n)
					},
				); err != nil {
					return nil, err
				}
			}

			// RLE int64 for sparse events and constants.
			if ds.Name == "sparse_events" || ds.Name == "constants" {
				if err := addRow(ds.Name, "rle-i64", n, n*8,
					func() ([][]byte, int, error) {
						return chunkBlocks(ds.IntValues, blockSize, func(chunk []int64) ([]byte, error) {
							return tscompress.EncodeInt64RLEBlock(chunk, 0, int64(len(chunk))), nil
						})
					},
					func(blocks [][]byte) error {
						return streamInt64Blocks(blocks, n)
					},
				); err != nil {
					return nil, err
				}
			}
		}

		// E. String label column codecs (constants dataset): RLE, Dictionary, Dictionary+RLE.
		if len(ds.Labels) == n {
			logicalStrBytes := 0
			for _, s := range ds.Labels {
				logicalStrBytes += len(s)
			}
			for _, sc := range []struct {
				name string
				enc  func([]string, int64, int64) []byte
			}{
				{"rle-string", tscompress.EncodeStringRLEBlock},
				{"dict-string", tscompress.EncodeStringDictBlock},
				{"dict-rle-string", tscompress.EncodeStringDictRLEBlock},
			} {
				encFn := sc.enc
				if err := addRow(ds.Name+"(labels)", sc.name, n, logicalStrBytes,
					func() ([][]byte, int, error) {
						return chunkBlocks(ds.Labels, blockSize, func(chunk []string) ([]byte, error) {
							return encFn(chunk, 0, int64(len(chunk))), nil
						})
					},
					func(blocks [][]byte) error {
						count := 0
						var sink int
						for _, b := range blocks {
							it, err := tscompress.NewStringIterator(b)
							if err != nil {
								return err
							}
							for it.Next() {
								sink += len(it.Value())
								count++
							}
							if it.Err() != nil {
								return it.Err()
							}
						}
						_ = sink
						if count != n {
							return fmt.Errorf("decoded %d != %d", count, n)
						}
						return nil
					},
				); err != nil {
					return nil, err
				}
			}
		}
	}

	return rows, nil
}

func streamFloatBlocks(blocks [][]byte, expected int) error {
	count := 0
	var sink float64
	for _, b := range blocks {
		it, err := tscompress.NewFloatIterator(b)
		if err != nil {
			return err
		}
		for it.Next() {
			sink += it.Value()
			count++
		}
		if it.Err() != nil {
			return it.Err()
		}
	}
	_ = sink
	if count != expected {
		return fmt.Errorf("decoded %d != %d", count, expected)
	}
	return nil
}

func streamInt64Blocks(blocks [][]byte, expected int) error {
	count := 0
	var sink int64
	for _, b := range blocks {
		it, err := tscompress.NewInt64Iterator(b)
		if err != nil {
			return err
		}
		for it.Next() {
			sink ^= it.Value()
			count++
		}
		if it.Err() != nil {
			return it.Err()
		}
	}
	_ = sink
	if count != expected {
		return fmt.Errorf("decoded %d != %d", count, expected)
	}
	return nil
}

// RunSeekGranularity benchmarks random Seek(targetTS) cost vs compression density across
// block sizes (e.g., 128, 1024, 8192).
func RunSeekGranularity(ds Dataset, blockSizes []int, numSeeks int, seed int64) ([]SeekGranularityRow, error) {
	n := len(ds.Timestamps)
	rng := rand.New(rand.NewSource(seed))
	targets := make([]int64, numSeeks)
	for i := range targets {
		targets[i] = ds.Timestamps[rng.Intn(n)]
	}

	logicalBytes := n * 16
	results := make([]SeekGranularityRow, 0, len(blockSizes))

	for _, bs := range blockSizes {
		blocks, _, _, err := tscompress.EncodeSeriesBlocks(ds.Timestamps, ds.Values, bs)
		if err != nil {
			return nil, err
		}
		totalBytes := 0
		for _, b := range blocks {
			totalBytes += len(b)
		}
		headerBytes := len(blocks) * tscompress.HeaderSize

		sr, err := tscompress.NewSeriesReader(blocks)
		if err != nil {
			return nil, err
		}

		// Warmup seeks.
		for i := 0; i < 64 && i < len(targets); i++ {
			if !sr.Seek(targets[i]) {
				return nil, fmt.Errorf("warmup seek failed for target %d", targets[i])
			}
		}

		runtime.GC()
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		start := time.Now()
		totalDecoded := 0
		for _, t := range targets {
			if !sr.Seek(t) {
				return nil, fmt.Errorf("seek failed for target %d (err=%v)", t, sr.Err())
			}
			totalDecoded += sr.LastSeekDecoded()
		}
		elapsed := time.Since(start)
		runtime.ReadMemStats(&after)

		results = append(results, SeekGranularityRow{
			BlockSize:         bs,
			Blocks:            len(blocks),
			TotalBytes:        totalBytes,
			HeaderBytes:       headerBytes,
			HeaderOverheadPct: 100.0 * float64(headerBytes) / float64(totalBytes),
			BitsPerSample:     float64(totalBytes*8) / float64(n),
			CompressionRatio:  float64(logicalBytes) / float64(totalBytes),
			AvgSeekNs:         float64(elapsed.Nanoseconds()) / float64(numSeeks),
			AvgPointsDecoded:  float64(totalDecoded) / float64(numSeeks),
			SeekAllocsPerOp:   int64(after.Mallocs-before.Mallocs) / int64(numSeeks),
		})
	}
	return results, nil
}

// PrintBenchmarkTable renders the compression & throughput report as a formatted table.
func PrintBenchmarkTable(w io.Writer, rows []BenchmarkRow, n, blockSize int) {
	fmt.Fprintf(w, "=== Time-Series & Columnar Compression Report (N=%d points, block_size=%d, headers+CRC32C included) ===\n\n", n, blockSize)
	hdr := fmt.Sprintf("%-18s %-17s %7s %8s %7s %8s %9s %9s %8s %9s %9s %7s",
		"DATASET", "CODEC", "LOG B/S", "CMP b/s", "RATIO",
		"ENC ns/s", "ENC smp/s", "ENC KB/op", "DEC ns/s", "DEC smp/s", "DEC B/op", "D_ALLOC")
	fmt.Fprintln(w, hdr)
	fmt.Fprintln(w, strings.Repeat("-", len(hdr)))

	for _, r := range rows {
		fmt.Fprintf(w, "%-18s %-17s %7.2f %8.2f %6.2fx %8.1f %8.1fM %9.1f %8.1f %8.1fM %9d %7d\n",
			r.Dataset,
			r.Codec,
			r.LogicalBytesSample,
			r.CompressedBitsSamp,
			r.CompressionRatio,
			r.EncodeNsPerOp,
			r.EncodeSamplesSec/1e6,
			float64(r.EncodeBytesPerOp)/1024.0,
			r.DecodeNsPerOp,
			r.DecodeSamplesSec/1e6,
			r.DecodeBytesPerOp,
			r.DecodeAllocsPerOp,
		)
	}
}

// PrintSeekGranularityTable renders the block-size vs seek-cost trade-off table.
func PrintSeekGranularityTable(w io.Writer, dsName string, rows []SeekGranularityRow, numSeeks int) {
	fmt.Fprintf(w, "\n=== Seek Granularity Trade-Off (%s, %d random seeks across SeriesReader) ===\n\n", dsName, numSeeks)
	hdr := fmt.Sprintf("%-10s %8s %11s %10s %9s %7s %11s %12s %10s",
		"BLOCK_SZ", "BLOCKS", "TOTAL_BYTES", "HDR_OVHD%", "b/sample", "RATIO", "AVG_SEEK_NS", "AVG_DECODED", "ALLOCS/SK")
	fmt.Fprintln(w, hdr)
	fmt.Fprintln(w, strings.Repeat("-", len(hdr)))
	for _, r := range rows {
		fmt.Fprintf(w, "%-10d %8d %11d %9.2f%% %9.2f %6.2fx %11.0f %12.1f %10d\n",
			r.BlockSize,
			r.Blocks,
			r.TotalBytes,
			r.HeaderOverheadPct,
			r.BitsPerSample,
			r.CompressionRatio,
			r.AvgSeekNs,
			r.AvgPointsDecoded,
			r.SeekAllocsPerOp,
		)
	}
}
