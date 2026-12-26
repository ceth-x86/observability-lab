package slo

import (
	"errors"
	"math"
	"testing"
	"time"
)

func TestCalculate_ExcludesMissingSamples(t *testing.T) {
	start := time.Date(2026, time.September, 8, 10, 0, 0, 0, time.UTC)
	config := Config{
		Objective:       0.8,
		Step:            time.Minute,
		AllowedLateness: 30 * time.Second,
		MissingPolicy:   MissingExclude,
		LatePolicy:      LateInclude,
	}
	samples := []Sample{
		{Timestamp: start, Good: 90, Total: 100},
		{Timestamp: start.Add(time.Minute), Good: 90, Total: 100},
		{Timestamp: start.Add(3 * time.Minute), Good: 90, Total: 100},
	}

	result, err := Calculate(config, start, start.Add(4*time.Minute), samples)
	if err != nil {
		t.Fatalf("Calculate() error = %v", err)
	}

	if result.Good != 270 || result.Bad != 30 || result.Total != 300 {
		t.Fatalf("counts = good:%d bad:%d total:%d, want 270/30/300", result.Good, result.Bad, result.Total)
	}
	if result.ExpectedSamples != 4 || result.PresentSamples != 3 || result.MissingSamples != 1 {
		t.Fatalf("sample counts = expected:%d present:%d missing:%d, want 4/3/1", result.ExpectedSamples, result.PresentSamples, result.MissingSamples)
	}
	assertClose(t, result.Coverage, 0.75)
	assertClose(t, result.GoodRatio, 0.9)
	assertClose(t, result.ErrorBudgetAllowed, 60)
	assertClose(t, result.ErrorBudgetConsumedFraction, 0.5)
	assertClose(t, result.ErrorBudgetRemaining, 30)
	assertClose(t, result.ErrorBudgetRemainingFraction, 0.5)
	assertClose(t, result.BurnRate, 0.5)
	if !result.TimeToExhaustionKnown {
		t.Fatal("time to exhaustion is unknown, want 4m")
	}
	assertDurationClose(t, result.TimeToExhaustion, 4*time.Minute)
}

func TestCalculate_TreatsMissingSamplesAsBad(t *testing.T) {
	start := time.Date(2026, time.September, 8, 10, 0, 0, 0, time.UTC)
	config := Config{
		Objective:     0.8,
		Step:          time.Minute,
		MissingPolicy: MissingTreatAsBad,
		LatePolicy:    LateInclude,
		MissingTotal:  100,
	}
	samples := []Sample{
		{Timestamp: start, Good: 90, Total: 100},
		{Timestamp: start.Add(time.Minute), Good: 90, Total: 100},
		{Timestamp: start.Add(3 * time.Minute), Good: 90, Total: 100},
	}

	result, err := Calculate(config, start, start.Add(4*time.Minute), samples)
	if err != nil {
		t.Fatalf("Calculate() error = %v", err)
	}

	if result.Good != 270 || result.Bad != 130 || result.Total != 400 {
		t.Fatalf("counts = good:%d bad:%d total:%d, want 270/130/400", result.Good, result.Bad, result.Total)
	}
	if result.ImputedTotal != 100 {
		t.Fatalf("imputed total = %d, want 100", result.ImputedTotal)
	}
	assertClose(t, result.ErrorBudgetRemaining, -50)
	assertClose(t, result.BurnRate, 1.625)
	if !result.TimeToExhaustionKnown || result.TimeToExhaustion != 0 {
		t.Fatalf("time to exhaustion = %s (known=%t), want exhausted", result.TimeToExhaustion, result.TimeToExhaustionKnown)
	}
}

func TestCalculate_AppliesLateSamplePolicies(t *testing.T) {
	start := time.Date(2026, time.September, 8, 10, 0, 0, 0, time.UTC)
	samples := []Sample{
		{Timestamp: start, ReceivedAt: start.Add(2 * time.Minute), Good: 50, Total: 100},
		{Timestamp: start.Add(time.Minute), Good: 100, Total: 100},
	}
	baseConfig := Config{
		Objective:       0.9,
		Step:            time.Minute,
		AllowedLateness: 30 * time.Second,
		MissingPolicy:   MissingExclude,
	}

	includeConfig := baseConfig
	includeConfig.LatePolicy = LateInclude
	included, err := Calculate(includeConfig, start, start.Add(2*time.Minute), samples)
	if err != nil {
		t.Fatalf("Calculate(include) error = %v", err)
	}
	if included.Total != 200 || included.LateSamples != 1 || included.DroppedLateSamples != 0 {
		t.Fatalf("included result = total:%d late:%d dropped:%d", included.Total, included.LateSamples, included.DroppedLateSamples)
	}

	dropConfig := baseConfig
	dropConfig.LatePolicy = LateDrop
	dropped, err := Calculate(dropConfig, start, start.Add(2*time.Minute), samples)
	if err != nil {
		t.Fatalf("Calculate(drop) error = %v", err)
	}
	if dropped.Total != 100 || dropped.LateSamples != 1 || dropped.DroppedLateSamples != 1 || dropped.MissingSamples != 1 {
		t.Fatalf("dropped result = total:%d late:%d dropped:%d missing:%d", dropped.Total, dropped.LateSamples, dropped.DroppedLateSamples, dropped.MissingSamples)
	}

	rejectConfig := baseConfig
	rejectConfig.LatePolicy = LateReject
	_, err = Calculate(rejectConfig, start, start.Add(2*time.Minute), samples)
	if !errors.Is(err, ErrLateSample) {
		t.Fatalf("Calculate(reject) error = %v, want ErrLateSample", err)
	}
}

func TestCalculate_RejectsMissingSamples(t *testing.T) {
	start := time.Date(2026, time.September, 8, 10, 0, 0, 0, time.UTC)
	config := Config{
		Objective:     0.99,
		Step:          time.Minute,
		MissingPolicy: MissingReject,
		LatePolicy:    LateInclude,
	}

	_, err := Calculate(config, start, start.Add(2*time.Minute), []Sample{{Timestamp: start, Good: 100, Total: 100}})
	if !errors.Is(err, ErrMissingData) {
		t.Fatalf("Calculate() error = %v, want ErrMissingData", err)
	}
}

func TestCalculate_NoBadEventsHasUnknownExhaustionTime(t *testing.T) {
	start := time.Date(2026, time.September, 8, 10, 0, 0, 0, time.UTC)
	config := Config{
		Objective:     0.99,
		Step:          time.Minute,
		MissingPolicy: MissingExclude,
		LatePolicy:    LateInclude,
	}

	result, err := Calculate(config, start, start.Add(time.Minute), []Sample{{Timestamp: start, Good: 100, Total: 100}})
	if err != nil {
		t.Fatalf("Calculate() error = %v", err)
	}
	if result.TimeToExhaustionKnown {
		t.Fatalf("time to exhaustion unexpectedly known: %s", result.TimeToExhaustion)
	}
}

func TestCalculate_ValidatesInput(t *testing.T) {
	start := time.Date(2026, time.September, 8, 10, 0, 0, 0, time.UTC)
	tests := []struct {
		name   string
		config Config
		end    time.Time
		sample Sample
		want   error
	}{
		{
			name:   "objective",
			config: Config{Objective: 1, Step: time.Minute},
			end:    start.Add(time.Minute),
			want:   ErrInvalidConfig,
		},
		{
			name:   "unaligned window",
			config: Config{Objective: 0.99, Step: time.Minute},
			end:    start.Add(90 * time.Second),
			want:   ErrInvalidConfig,
		},
		{
			name:   "good exceeds total",
			config: Config{Objective: 0.99, Step: time.Minute},
			end:    start.Add(time.Minute),
			sample: Sample{Timestamp: start, Good: 101, Total: 100},
			want:   ErrInvalidSample,
		},
		{
			name:   "no usable data",
			config: Config{Objective: 0.99, Step: time.Minute},
			end:    start.Add(time.Minute),
			want:   ErrNoData,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var samples []Sample
			if !test.sample.Timestamp.IsZero() {
				samples = []Sample{test.sample}
			}
			result, err := Calculate(test.config, start, test.end, samples)
			if !errors.Is(err, test.want) {
				t.Fatalf("Calculate() error = %v, want %v", err, test.want)
			}
			if test.want == ErrNoData && result.Coverage != 0 {
				t.Fatalf("no-data coverage = %f, want 0", result.Coverage)
			}
		})
	}
}

func assertClose(t *testing.T, actual, expected float64) {
	t.Helper()
	if math.Abs(actual-expected) > 1e-9 {
		t.Fatalf("value = %f, want %f", actual, expected)
	}
}

func assertDurationClose(t *testing.T, actual, expected time.Duration) {
	t.Helper()
	difference := actual - expected
	if difference < 0 {
		difference = -difference
	}
	if difference > time.Microsecond {
		t.Fatalf("duration = %s, want %s", actual, expected)
	}
}
