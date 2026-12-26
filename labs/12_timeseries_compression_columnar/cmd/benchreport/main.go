package main

import (
	"flag"
	"fmt"
	"os"
	"time"

	"12_timeseries_compression_columnar/lab"
)

func main() {
	points := flag.Int("points", 100_000, "number of points generated per synthetic series")
	blockSize := flag.Int("block-size", 1024, "number of points per compressed block")
	seed := flag.Int64("seed", 42, "deterministic PRNG seed")
	seeks := flag.Int("seeks", 2000, "number of random seeks for granularity benchmark")
	benchTime := flag.Duration("bench-time", 60*time.Millisecond, "minimum measurement window per codec")
	failureScenario := flag.Bool("failure-scenario", false, "run the vendor-benchmark trap failure scenario")
	flag.Parse()

	if *failureScenario {
		metrics, err := lab.RunFailureScenario(*points, *blockSize, *seed)
		if err != nil {
			fmt.Fprintf(os.Stderr, "failure scenario error: %v\n", err)
			os.Exit(1)
		}
		lab.PrintFailureScenario(os.Stdout, metrics)
		return
	}

	datasets := lab.GenerateAllDatasets(*points, *seed)
	rows, err := lab.RunCompressionMatrix(datasets, *blockSize, *benchTime)
	if err != nil {
		fmt.Fprintf(os.Stderr, "benchmark report error: %v\n", err)
		os.Exit(1)
	}
	lab.PrintBenchmarkTable(os.Stdout, rows, *points, *blockSize)

	seekRows, err := lab.RunSeekGranularity(datasets[0], []int{128, 1024, 8192}, *seeks, *seed)
	if err != nil {
		fmt.Fprintf(os.Stderr, "seek granularity error: %v\n", err)
		os.Exit(1)
	}
	lab.PrintSeekGranularityTable(os.Stdout, datasets[0].Name, seekRows, *seeks)
}
