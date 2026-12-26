package main

import (
	"fmt"
	"os"
	"time"

	"03_slo_error_budget_burn_rate/slo"
)

const (
	latencyThreshold = 500 * time.Millisecond
	sloObjective     = 0.99
	minimumEvents    = 100
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	start := time.Date(2026, time.September, 8, 10, 0, 0, 0, time.UTC)
	buckets := GenerateWorkload(start, 60)

	// 1. Evaluate alert strategies across 5-minute rolling windows
	alertResults := make([]AlertResult, 0, len(buckets)/5)
	for offset := 0; offset < len(buckets); offset += 5 {
		res := EvaluateAlerts(buckets[offset:offset+5], latencyThreshold, sloObjective, minimumEvents)
		alertResults = append(alertResults, res)
	}
	PrintAlertComparison(alertResults, latencyThreshold, sloObjective, minimumEvents)

	// 2. Evaluate data-quality policies on missing and late telemetry
	samples := MetricSamples(buckets, 17, latencyThreshold)
	policyConfigs := []struct {
		name          string
		missingPolicy slo.MissingPolicy
		latePolicy    slo.LatePolicy
		missingTotal  uint64
	}{
		{name: "exclude missing, include late", missingPolicy: slo.MissingExclude, latePolicy: slo.LateInclude},
		{name: "exclude missing, drop late", missingPolicy: slo.MissingExclude, latePolicy: slo.LateDrop},
		{name: "missing as bad, include late", missingPolicy: slo.MissingTreatAsBad, latePolicy: slo.LateInclude, missingTotal: 10},
	}

	policyResults := make([]PolicyScenarioResult, 0, len(policyConfigs))
	for _, sc := range policyConfigs {
		res, err := slo.Calculate(slo.Config{
			Objective:       sloObjective,
			Step:            time.Minute,
			AllowedLateness: 90 * time.Second,
			MissingPolicy:   sc.missingPolicy,
			LatePolicy:      sc.latePolicy,
			MissingTotal:    sc.missingTotal,
		}, start, start.Add(60*time.Minute), samples)
		if err != nil {
			return fmt.Errorf("calculate %q: %w", sc.name, err)
		}
		policyResults = append(policyResults, PolicyScenarioResult{Name: sc.name, Result: res})
	}
	PrintPolicyComparison(policyResults)

	return nil
}
