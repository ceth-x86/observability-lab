package main

import (
	"flag"
	"fmt"
	"os"
	"slices"

	"11_inverted_index_postings_sketches/index"
	"11_inverted_index_postings_sketches/probabilistic"
)

type LabelStat struct {
	Name             string
	UniqueValuesEst  uint64
	TotalOccurrences uint64
	IndexCostBytes   uint64
}

type HeavyHitter struct {
	LabelPair string
	Estimated uint32
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	fs := flag.NewFlagSet("cardinality-tool", flag.ContinueOnError)
	seriesCount := fs.Int("series", 500_000, "number of synthetic series to analyze")
	topK := fs.Int("top", 10, "number of top heavy hitters to display")
	if err := fs.Parse(args); err != nil {
		return err
	}

	fmt.Println("==========================================================================================================")
	fmt.Printf("CARDINALITY TOOL & INDEX COST MODEL ANALYZER (Analyzing %d Series)\n", *seriesCount)
	fmt.Println("==========================================================================================================")

	// Sketches
	cms, _ := probabilistic.NewCountMinSketch(0.001, 0.01)
	hllMap := make(map[string]*probabilistic.HyperLogLog)
	seenLabels := make(map[string]map[string]struct{})
	labelTotals := make(map[string]uint64)

	// Pre-seed known label names for tracking
	trackedNames := []string{"job", "env", "status", "region", "customer_id", "endpoint"}
	for _, name := range trackedNames {
		hllMap[name], _ = probabilistic.NewHyperLogLog(14)
		seenLabels[name] = make(map[string]struct{})
	}

	// Generate stream and feed into probabilistic sketches
	for i := 1; i <= *seriesCount; i++ {
		sid := index.SeriesID(i)

		// Skewed distributions
		env := "prod"
		if sid%5 == 0 {
			env = "staging"
		} else if sid%20 == 0 {
			env = "dev"
		}

		status := "200"
		if sid%100 == 0 {
			status = "503"
		} else if sid%25 == 0 {
			status = "500"
		}

		region := "us-east-1"
		if sid%3 == 0 {
			region = "eu-central-1"
		} else if sid%7 == 0 {
			region = "ap-southeast-1"
		}

		job := fmt.Sprintf("service_%d", sid%40)
		endpoint := fmt.Sprintf("/api/v1/resource_%d", sid%200)
		customer := fmt.Sprintf("cust_%06d", sid) // high cardinality

		pairs := [][2]string{
			{"env", env},
			{"status", status},
			{"region", region},
			{"job", job},
			{"endpoint", endpoint},
			{"customer_id", customer},
		}

		for _, p := range pairs {
			name, val := p[0], p[1]
			pairKey := name + "=" + val
			cms.Add([]byte(pairKey), 1)
			hllMap[name].Add([]byte(val))
			labelTotals[name]++

			// Keep tracked unique candidates for Heavy Hitters report
			if len(seenLabels[name]) < 500 {
				seenLabels[name][val] = struct{}{}
			}
		}
	}

	// 1. Index Cost Model by Dimension
	var stats []LabelStat
	for _, name := range trackedNames {
		uniqueEst := hllMap[name].Count()
		totalOcc := labelTotals[name]
		// Cost model: each posting list entry is uint32 (4 bytes) + dictionary pointer overhead (~16 bytes)
		costBytes := totalOcc*4 + uniqueEst*16

		stats = append(stats, LabelStat{
			Name:             name,
			UniqueValuesEst:  uniqueEst,
			TotalOccurrences: totalOcc,
			IndexCostBytes:   costBytes,
		})
	}

	// Sort by index cost descending
	slices.SortFunc(stats, func(a, b LabelStat) int {
		if a.IndexCostBytes > b.IndexCostBytes {
			return -1
		}
		if a.IndexCostBytes < b.IndexCostBytes {
			return 1
		}
		return 0
	})

	fmt.Printf("%-16s %18s %18s %16s %14s\n",
		"LABEL NAME", "EST. UNIQUE VALUES", "POSTINGS ENTRIES", "EST. INDEX SIZE", "ASSESSMENT")
	fmt.Println("----------------------------------------------------------------------------------------------------------")
	for _, s := range stats {
		assessment := "bounded"
		if float64(s.UniqueValuesEst)/float64(*seriesCount) > 0.5 {
			assessment = "HIGH CARDINALITY!"
		} else if s.UniqueValuesEst < 10 {
			assessment = "low-cardinality"
		}

		costStr := formatBytes(s.IndexCostBytes)
		fmt.Printf("%-16s %18d %18d %16s %14s\n",
			s.Name, s.UniqueValuesEst, s.TotalOccurrences, costStr, assessment)
	}

	// 2. Heavy Hitters (Most frequent label pairs)
	fmt.Println("\n----------------------------------------------------------------------------------------------------------")
	fmt.Printf("TOP %d HEAVY HITTERS (Identified via Count-Min Sketch)\n", *topK)
	fmt.Println("----------------------------------------------------------------------------------------------------------")

	var candidates []HeavyHitter
	for name, valMap := range seenLabels {
		for val := range valMap {
			pair := name + "=" + val
			est := cms.Estimate([]byte(pair))
			candidates = append(candidates, HeavyHitter{LabelPair: pair, Estimated: est})
		}
	}

	slices.SortFunc(candidates, func(a, b HeavyHitter) int {
		if a.Estimated > b.Estimated {
			return -1
		}
		if a.Estimated < b.Estimated {
			return 1
		}
		return 0
	})

	limit := *topK
	if limit > len(candidates) {
		limit = len(candidates)
	}

	fmt.Printf("%-36s %16s %18s\n", "LABEL PAIR", "SERIES COUNT", "SHARE OF TOTAL")
	fmt.Println("----------------------------------------------------------------------------------------------------------")
	for i := 0; i < limit; i++ {
		c := candidates[i]
		share := float64(c.Estimated) / float64(*seriesCount) * 100
		fmt.Printf("%-36s %16d %17.2f%%\n", c.LabelPair, c.Estimated, share)
	}

	fmt.Println("----------------------------------------------------------------------------------------------------------")
	fmt.Println("Architectural Recommendations:")
	fmt.Println("1. Label 'customer_id' matches series 1:1, destroying TSDB posting list efficiency. Move to trace span attributes.")
	fmt.Println("2. Label pairs with >80% share (e.g. status=200, env=prod) have near-universal postings; never use as driving iterators.")
	fmt.Println("==========================================================================================================")

	return nil
}

func formatBytes(b uint64) string {
	if b < 1024 {
		return fmt.Sprintf("%d B", b)
	} else if b < 1024*1024 {
		return fmt.Sprintf("%.2f KB", float64(b)/1024)
	}
	return fmt.Sprintf("%.2f MB", float64(b)/(1024*1024))
}
