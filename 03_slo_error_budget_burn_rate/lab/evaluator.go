package main

import (
	"math"
	"slices"
	"time"
)

type AlertResult struct {
	Start             time.Time
	Total             int
	HasData           bool
	Mean              time.Duration
	P99               time.Duration
	GoodRatio         float64
	BurnRate          float64
	SufficientTraffic bool // true if Total >= minEvents
	MeanAlertRaw      bool // unsuppressed mean alert
	P99AlertRaw       bool // unsuppressed p99 alert
	RatioAlertRaw     bool // unsuppressed threshold-ratio alert
	MeanAlert         bool // alert after applying traffic-volume gate
	P99Alert          bool // alert after applying traffic-volume gate
	RatioAlert        bool // alert after applying traffic-volume gate
}

// EvaluateAlerts calculates three distinct alerting strategies across a slice of buckets:
// 1. Mean Alert: checks if average latency > threshold.
// 2. p99 Alert: checks if 99th percentile latency > threshold.
// 3. Threshold-Ratio SLI: checks if good/valid ratio < target SLO.
// Applies traffic volume gating (minEvents) equally across all three strategies for an apples-to-apples comparison.
func EvaluateAlerts(buckets []Bucket, latencyThreshold time.Duration, sloObjective float64, minEvents int) AlertResult {
	if len(buckets) == 0 {
		return AlertResult{
			HasData: false,
		}
	}

	totalRequests := 0
	for _, item := range buckets {
		totalRequests += len(item.Requests)
	}

	if totalRequests == 0 {
		return AlertResult{
			Start:   buckets[0].Timestamp,
			Total:   0,
			HasData: false,
		}
	}

	latencies := make([]time.Duration, 0, totalRequests)
	for _, item := range buckets {
		for _, req := range item.Requests {
			latencies = append(latencies, req.Latency)
		}
	}

	var sum time.Duration
	good := 0
	for _, lat := range latencies {
		sum += lat
		if lat <= latencyThreshold {
			good++
		}
	}

	goodRatio := float64(good) / float64(totalRequests)
	mean := time.Duration(int64(sum) / int64(totalRequests))
	p99 := calculatePercentile(latencies, 0.99)
	sufficientTraffic := totalRequests >= minEvents

	meanAlertRaw := mean > latencyThreshold
	p99AlertRaw := p99 > latencyThreshold
	ratioAlertRaw := goodRatio < sloObjective

	return AlertResult{
		Start:             buckets[0].Timestamp,
		Total:             totalRequests,
		HasData:           true,
		Mean:              mean,
		P99:               p99,
		GoodRatio:         goodRatio,
		BurnRate:          ((1 - goodRatio) / (1 - sloObjective)),
		SufficientTraffic: sufficientTraffic,
		MeanAlertRaw:      meanAlertRaw,
		P99AlertRaw:       p99AlertRaw,
		RatioAlertRaw:     ratioAlertRaw,
		MeanAlert:         sufficientTraffic && meanAlertRaw,
		P99Alert:          sufficientTraffic && p99AlertRaw,
		RatioAlert:        sufficientTraffic && ratioAlertRaw,
	}
}

// calculatePercentile sorts durations using slices.Sort and computes the percentile via nearest-rank.
func calculatePercentile(values []time.Duration, p float64) time.Duration {
	if len(values) == 0 {
		return 0
	}
	ordered := append([]time.Duration(nil), values...)
	slices.Sort(ordered)
	rank := int(math.Ceil(p*float64(len(ordered)))) - 1
	if rank < 0 {
		rank = 0
	}
	return ordered[rank]
}
