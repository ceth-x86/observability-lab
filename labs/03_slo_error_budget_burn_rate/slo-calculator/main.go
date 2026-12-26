package main

import (
	"encoding/csv"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"03_slo_error_budget_burn_rate/slo"
)

type options struct {
	input           string
	objective       float64
	start           string
	end             string
	step            time.Duration
	allowedLateness time.Duration
	missingPolicy   string
	latePolicy      string
	missingTotal    uint64
}

func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string, stdin io.Reader, stdout io.Writer) error {
	var opts options
	flags := flag.NewFlagSet("slo-calculator", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.StringVar(&opts.input, "input", "-", "CSV file, or - for stdin")
	flags.Float64Var(&opts.objective, "objective", 0.99, "SLO objective as a ratio")
	flags.StringVar(&opts.start, "start", "", "window start in RFC3339")
	flags.StringVar(&opts.end, "end", "", "window end in RFC3339 (exclusive)")
	flags.DurationVar(&opts.step, "step", time.Minute, "expected sample interval")
	flags.DurationVar(&opts.allowedLateness, "allowed-lateness", 0, "maximum timestamp-to-receive delay")
	flags.StringVar(&opts.missingPolicy, "missing", "exclude", "missing policy: exclude, bad, reject")
	flags.StringVar(&opts.latePolicy, "late", "include", "late policy: include, drop, reject")
	flags.Uint64Var(&opts.missingTotal, "missing-total", 0, "request estimate per missing sample for -missing=bad")
	if err := flags.Parse(args); err != nil {
		return fmt.Errorf("parse flags: %w", err)
	}
	if opts.start == "" || opts.end == "" {
		return errors.New("both -start and -end are required")
	}

	start, err := time.Parse(time.RFC3339Nano, opts.start)
	if err != nil {
		return fmt.Errorf("parse -start: %w", err)
	}
	end, err := time.Parse(time.RFC3339Nano, opts.end)
	if err != nil {
		return fmt.Errorf("parse -end: %w", err)
	}
	missingPolicy, err := parseMissingPolicy(opts.missingPolicy)
	if err != nil {
		return err
	}
	latePolicy, err := parseLatePolicy(opts.latePolicy)
	if err != nil {
		return err
	}

	input := stdin
	if opts.input != "-" {
		file, err := os.Open(opts.input)
		if err != nil {
			return fmt.Errorf("open input: %w", err)
		}
		defer file.Close()
		input = file
	}

	samples, err := readSamples(input)
	if err != nil {
		return err
	}
	result, err := slo.Calculate(slo.Config{
		Objective:       opts.objective,
		Step:            opts.step,
		AllowedLateness: opts.allowedLateness,
		MissingPolicy:   missingPolicy,
		LatePolicy:      latePolicy,
		MissingTotal:    opts.missingTotal,
	}, start, end, samples)
	if err != nil {
		return fmt.Errorf("calculate SLO: %w", err)
	}

	writeResult(stdout, result)
	return nil
}

func readSamples(input io.Reader) ([]slo.Sample, error) {
	reader := csv.NewReader(input)
	reader.TrimLeadingSpace = true
	header, err := reader.Read()
	if err != nil {
		return nil, fmt.Errorf("read CSV header: %w", err)
	}
	columns, err := columnIndexes(header)
	if err != nil {
		return nil, err
	}

	var samples []slo.Sample
	for line := 2; ; line++ {
		record, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("read CSV line %d: %w", line, err)
		}

		timestamp, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(record[columns["timestamp"]]))
		if err != nil {
			return nil, fmt.Errorf("parse timestamp on CSV line %d: %w", line, err)
		}
		var receivedAt time.Time
		receivedValue := strings.TrimSpace(record[columns["received_at"]])
		if receivedValue != "" {
			receivedAt, err = time.Parse(time.RFC3339Nano, receivedValue)
			if err != nil {
				return nil, fmt.Errorf("parse received_at on CSV line %d: %w", line, err)
			}
		}
		good, err := strconv.ParseUint(strings.TrimSpace(record[columns["good"]]), 10, 64)
		if err != nil {
			return nil, fmt.Errorf("parse good on CSV line %d: %w", line, err)
		}
		total, err := strconv.ParseUint(strings.TrimSpace(record[columns["total"]]), 10, 64)
		if err != nil {
			return nil, fmt.Errorf("parse total on CSV line %d: %w", line, err)
		}
		samples = append(samples, slo.Sample{
			Timestamp:  timestamp,
			ReceivedAt: receivedAt,
			Good:       good,
			Total:      total,
		})
	}
	return samples, nil
}

func columnIndexes(header []string) (map[string]int, error) {
	required := []string{"timestamp", "received_at", "good", "total"}
	columns := make(map[string]int, len(header))
	for index, name := range header {
		columns[strings.ToLower(strings.TrimSpace(name))] = index
	}
	for _, name := range required {
		if _, ok := columns[name]; !ok {
			return nil, fmt.Errorf("CSV header is missing %q", name)
		}
	}
	return columns, nil
}

func parseMissingPolicy(value string) (slo.MissingPolicy, error) {
	switch strings.ToLower(value) {
	case "exclude":
		return slo.MissingExclude, nil
	case "bad":
		return slo.MissingTreatAsBad, nil
	case "reject":
		return slo.MissingReject, nil
	default:
		return 0, fmt.Errorf("unknown -missing policy %q", value)
	}
}

func parseLatePolicy(value string) (slo.LatePolicy, error) {
	switch strings.ToLower(value) {
	case "include":
		return slo.LateInclude, nil
	case "drop":
		return slo.LateDrop, nil
	case "reject":
		return slo.LateReject, nil
	default:
		return 0, fmt.Errorf("unknown -late policy %q", value)
	}
}

func writeResult(output io.Writer, result slo.Result) {
	fmt.Fprintf(output, "window: %s .. %s\n", result.WindowStart.Format(time.RFC3339), result.WindowEnd.Format(time.RFC3339))
	fmt.Fprintf(output, "good / total: %d / %d (%.4f%%)\n", result.Good, result.Total, result.GoodRatio*100)
	fmt.Fprintf(output, "error budget: allowed=%.2f consumed=%d (%.2f%%) remaining=%.2f (%.2f%%)\n",
		result.ErrorBudgetAllowed,
		result.ErrorBudgetConsumed,
		result.ErrorBudgetConsumedFraction*100,
		result.ErrorBudgetRemaining,
		result.ErrorBudgetRemainingFraction*100,
	)
	fmt.Fprintf(output, "burn rate: %.3fx\n", result.BurnRate)
	if result.TimeToExhaustionKnown {
		fmt.Fprintf(output, "time to exhaustion: %s\n", result.TimeToExhaustion.Round(time.Second))
	} else {
		fmt.Fprintln(output, "time to exhaustion: not finite (no bad events)")
	}
	fmt.Fprintf(output, "samples: expected=%d present=%d missing=%d coverage=%.2f%% late=%d dropped_late=%d imputed_total=%d\n",
		result.ExpectedSamples,
		result.PresentSamples,
		result.MissingSamples,
		result.Coverage*100,
		result.LateSamples,
		result.DroppedLateSamples,
		result.ImputedTotal,
	)
}
