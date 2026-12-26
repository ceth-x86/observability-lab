package main

import (
	"time"

	"03_slo_error_budget_burn_rate/slo"
)

type Request struct {
	Timestamp time.Time
	Latency   time.Duration
}

type Bucket struct {
	Timestamp  time.Time
	ReceivedAt time.Time
	Requests   []Request
}

// GenerateWorkload generates a deterministic 60-minute workload containing three distinct phases:
// 1. Normal traffic: 200 req/min with a rare slow tail (0.5% requests taking 1s).
// 2. Low-traffic window (10:15 - 10:20): only 10 req/min, with exactly 1 slow request across the 5-minute span.
// 3. Service degradation (10:40 - 10:45): 200 req/min, with 4% of requests taking 1s.
func GenerateWorkload(start time.Time, minutes int) []Bucket {
	buckets := make([]Bucket, 0, minutes)
	for minute := range minutes {
		requestsPerMinute := 200
		slowRequests := 1
		if minute >= 15 && minute < 20 {
			requestsPerMinute = 10
			slowRequests = 0
			if minute == 15 {
				slowRequests = 1
			}
		}
		if minute >= 40 && minute < 45 {
			slowRequests = 8
		}

		bucketTime := start.Add(time.Duration(minute) * time.Minute)
		item := Bucket{
			Timestamp:  bucketTime,
			ReceivedAt: bucketTime.Add(15 * time.Second),
			Requests:   make([]Request, 0, requestsPerMinute),
		}
		if minute == 42 {
			item.ReceivedAt = bucketTime.Add(3 * time.Minute)
		}
		for requestIndex := range requestsPerMinute {
			latency := time.Duration(10+(minute*7+requestIndex*13)%11) * time.Millisecond
			if requestIndex >= requestsPerMinute-slowRequests {
				latency = time.Second
			}
			item.Requests = append(item.Requests, Request{
				Timestamp: bucketTime.Add(time.Duration(requestIndex) * time.Millisecond),
				Latency:   latency,
			})
		}
		buckets = append(buckets, item)
	}
	return buckets
}

// MetricSamples converts raw per-request buckets into aggregated slo.Sample metric points.
// Allows simulating telemetry delivery dropouts (e.g. omitted missingMinute).
func MetricSamples(buckets []Bucket, missingMinute int, latencyThreshold time.Duration) []slo.Sample {
	samples := make([]slo.Sample, 0, len(buckets)-1)
	for minute, item := range buckets {
		if minute == missingMinute {
			continue
		}
		good := uint64(0)
		for _, req := range item.Requests {
			if req.Latency <= latencyThreshold {
				good++
			}
		}
		samples = append(samples, slo.Sample{
			Timestamp:  item.Timestamp,
			ReceivedAt: item.ReceivedAt,
			Good:       good,
			Total:      uint64(len(item.Requests)),
		})
	}
	return samples
}
