package slo

import (
	"errors"
	"fmt"
	"math"
	"time"
)

var (
	ErrInvalidConfig = errors.New("invalid SLO calculator configuration")
	ErrInvalidSample = errors.New("invalid SLO sample")
	ErrMissingData   = errors.New("SLO window contains missing samples")
	ErrLateSample    = errors.New("SLO window contains a late sample")
	ErrNoData        = errors.New("SLO window contains no usable data")
)

type MissingPolicy uint8

const (
	MissingExclude MissingPolicy = iota
	MissingTreatAsBad
	MissingReject
)

type LatePolicy uint8

const (
	LateInclude LatePolicy = iota
	LateDrop
	LateReject
)

// Config defines the SLO target, sample cadence, and data-quality policies.
type Config struct {
	// Objective is the required good-event ratio, strictly between 0 and 1.
	Objective float64
	// Step is both the expected interval between samples and the width of a sample slot.
	Step time.Duration
	// AllowedLateness is the maximum ReceivedAt-Timestamp delay before a sample is late.
	AllowedLateness time.Duration
	// MissingPolicy controls how time slots without an accepted sample are handled.
	MissingPolicy MissingPolicy
	// LatePolicy controls how samples exceeding AllowedLateness are handled.
	LatePolicy LatePolicy
	// MissingTotal is the number of valid-but-bad events imputed per missing slot.
	MissingTotal uint64
}

// Sample contains Delta good and valid event counts for one point in event time.
type Sample struct {
	// Timestamp is the event time used to place the sample into a window slot.
	Timestamp time.Time
	// ReceivedAt is the ingest time; the zero value means the sample arrived at Timestamp.
	ReceivedAt time.Time
	// Good is the number of valid events satisfying the SLI criterion.
	Good uint64
	// Total is the number of valid events and must be greater than or equal to Good.
	Total uint64
}

// Result contains the SLO calculation and telemetry-quality diagnostics for a window.
type Result struct {
	// WindowStart is the inclusive start of the evaluated window.
	WindowStart time.Time
	// WindowEnd is the exclusive end of the evaluated window.
	WindowEnd time.Time

	// Good is the aggregated number of events satisfying the SLI criterion.
	Good uint64
	// Bad is Total-Good, including any events imputed by the missing-data policy.
	Bad uint64
	// Total is the aggregated number of valid events used as the SLI denominator.
	Total uint64

	// GoodRatio is Good/Total and represents the measured SLI.
	GoodRatio float64
	// ErrorBudgetAllowed is Total multiplied by 1-Objective.
	ErrorBudgetAllowed float64
	// ErrorBudgetConsumed is the number of bad events charged to the budget.
	ErrorBudgetConsumed uint64
	// ErrorBudgetConsumedFraction is ErrorBudgetConsumed/ErrorBudgetAllowed.
	ErrorBudgetConsumedFraction float64
	// ErrorBudgetRemaining is ErrorBudgetAllowed-ErrorBudgetConsumed and may be negative.
	ErrorBudgetRemaining float64
	// ErrorBudgetRemainingFraction is the signed fraction of the original budget left.
	ErrorBudgetRemainingFraction float64
	// BurnRate is the observed bad-event ratio divided by 1-Objective.
	BurnRate float64
	// TimeToExhaustion estimates when the remaining budget reaches zero at the current burn rate.
	TimeToExhaustion time.Duration
	// TimeToExhaustionKnown reports whether TimeToExhaustion is finite or already zero.
	TimeToExhaustionKnown bool

	// ExpectedSamples is the number of Step-sized slots in the requested window.
	ExpectedSamples int64
	// PresentSamples is the number of unique slots containing an accepted sample.
	PresentSamples int64
	// MissingSamples is ExpectedSamples-PresentSamples.
	MissingSamples int64
	// LateSamples is the number of samples whose ingest delay exceeded AllowedLateness.
	LateSamples int64
	// DroppedLateSamples is the subset of LateSamples removed by LateDrop.
	DroppedLateSamples int64
	// ImputedTotal is the number of valid-but-bad events added by MissingTreatAsBad.
	ImputedTotal uint64
	// Coverage is PresentSamples/ExpectedSamples before missing-data imputation.
	Coverage float64
}

func Calculate(config Config, start, end time.Time, samples []Sample) (Result, error) {
	if err := validateConfig(config, start, end); err != nil {
		return Result{}, err
	}

	expectedSamples := int64(end.Sub(start) / config.Step)
	presentSlots := make(map[int64]struct{}, len(samples))
	result := Result{
		WindowStart:     start,
		WindowEnd:       end,
		ExpectedSamples: expectedSamples,
	}

	for sampleIndex, sample := range samples {
		if sample.Timestamp.Before(start) || !sample.Timestamp.Before(end) {
			continue
		}
		if sample.Good > sample.Total {
			return Result{}, fmt.Errorf("%w at index %d: good (%d) exceeds total (%d)", ErrInvalidSample, sampleIndex, sample.Good, sample.Total)
		}

		receivedAt := sample.ReceivedAt
		if receivedAt.IsZero() {
			receivedAt = sample.Timestamp
		}
		if receivedAt.Before(sample.Timestamp) {
			return Result{}, fmt.Errorf("%w at index %d: received_at precedes timestamp", ErrInvalidSample, sampleIndex)
		}

		late := receivedAt.Sub(sample.Timestamp) > config.AllowedLateness
		if late {
			result.LateSamples++
			switch config.LatePolicy {
			case LateDrop:
				result.DroppedLateSamples++
				continue
			case LateReject:
				return Result{}, fmt.Errorf("%w at index %d: delay %s exceeds %s", ErrLateSample, sampleIndex, receivedAt.Sub(sample.Timestamp), config.AllowedLateness)
			}
		}

		var ok bool
		result.Good, ok = checkedAdd(result.Good, sample.Good)
		if !ok {
			return Result{}, fmt.Errorf("%w: good count overflows uint64", ErrInvalidSample)
		}
		result.Total, ok = checkedAdd(result.Total, sample.Total)
		if !ok {
			return Result{}, fmt.Errorf("%w: total count overflows uint64", ErrInvalidSample)
		}

		slot := int64(sample.Timestamp.Sub(start) / config.Step)
		presentSlots[slot] = struct{}{}
	}

	result.PresentSamples = int64(len(presentSlots))
	result.MissingSamples = result.ExpectedSamples - result.PresentSamples
	result.Coverage = float64(result.PresentSamples) / float64(result.ExpectedSamples)

	switch config.MissingPolicy {
	case MissingTreatAsBad:
		imputedTotal, ok := checkedMultiply(uint64(result.MissingSamples), config.MissingTotal)
		if !ok {
			return Result{}, fmt.Errorf("%w: imputed total count overflows uint64", ErrInvalidConfig)
		}
		result.ImputedTotal = imputedTotal
		result.Total, ok = checkedAdd(result.Total, imputedTotal)
		if !ok {
			return Result{}, fmt.Errorf("%w: total count overflows uint64 after missing-data imputation", ErrInvalidSample)
		}
	case MissingReject:
		if result.MissingSamples > 0 {
			return Result{}, fmt.Errorf("%w: got %d of %d expected intervals", ErrMissingData, result.PresentSamples, result.ExpectedSamples)
		}
	}

	if result.Total == 0 {
		return result, ErrNoData
	}

	result.Bad = result.Total - result.Good
	result.GoodRatio = float64(result.Good) / float64(result.Total)
	errorBudgetRatio := 1 - config.Objective
	result.ErrorBudgetAllowed = float64(result.Total) * errorBudgetRatio
	result.ErrorBudgetConsumed = result.Bad
	result.ErrorBudgetConsumedFraction = float64(result.Bad) / result.ErrorBudgetAllowed
	result.ErrorBudgetRemaining = result.ErrorBudgetAllowed - float64(result.Bad)
	result.ErrorBudgetRemainingFraction = result.ErrorBudgetRemaining / result.ErrorBudgetAllowed
	result.BurnRate = (float64(result.Bad) / float64(result.Total)) / errorBudgetRatio

	if result.ErrorBudgetRemaining <= 0 {
		result.TimeToExhaustionKnown = true
		return result, nil
	}
	if result.Bad == 0 {
		return result, nil
	}

	timeToExhaustion := float64(end.Sub(start)) * result.ErrorBudgetRemainingFraction / result.BurnRate
	if timeToExhaustion > float64(math.MaxInt64) {
		result.TimeToExhaustion = time.Duration(math.MaxInt64)
	} else {
		result.TimeToExhaustion = time.Duration(timeToExhaustion)
	}
	result.TimeToExhaustionKnown = true

	return result, nil
}

func validateConfig(config Config, start, end time.Time) error {
	if !(config.Objective > 0 && config.Objective < 1) {
		return fmt.Errorf("%w: objective must be between 0 and 1", ErrInvalidConfig)
	}
	if config.Step <= 0 {
		return fmt.Errorf("%w: step must be positive", ErrInvalidConfig)
	}
	if config.AllowedLateness < 0 {
		return fmt.Errorf("%w: allowed lateness cannot be negative", ErrInvalidConfig)
	}
	if !end.After(start) {
		return fmt.Errorf("%w: window end must be after start", ErrInvalidConfig)
	}
	if end.Sub(start)%config.Step != 0 {
		return fmt.Errorf("%w: window length must be divisible by step", ErrInvalidConfig)
	}
	if config.MissingPolicy > MissingReject {
		return fmt.Errorf("%w: unknown missing-data policy %d", ErrInvalidConfig, config.MissingPolicy)
	}
	if config.LatePolicy > LateReject {
		return fmt.Errorf("%w: unknown late-sample policy %d", ErrInvalidConfig, config.LatePolicy)
	}
	if config.MissingPolicy == MissingTreatAsBad && config.MissingTotal == 0 {
		return fmt.Errorf("%w: missing total must be positive when missing samples are treated as bad", ErrInvalidConfig)
	}
	return nil
}

func checkedAdd(left, right uint64) (uint64, bool) {
	if math.MaxUint64-left < right {
		return 0, false
	}
	return left + right, true
}

func checkedMultiply(left, right uint64) (uint64, bool) {
	if left != 0 && right > math.MaxUint64/left {
		return 0, false
	}
	return left * right, true
}
