package main

import (
	"testing"
	"time"
)

func TestSyntheticWorkload_ExposesAlertTradeoffs(t *testing.T) {
	start := time.Date(2026, time.September, 8, 10, 0, 0, 0, time.UTC)
	buckets := GenerateWorkload(start, 60)

	for offset := 0; offset < len(buckets); offset += 5 {
		result := EvaluateAlerts(buckets[offset:offset+5], latencyThreshold, sloObjective, minimumEvents)
		minute := offset

		// Mean latency stays below the threshold across all windows.
		if result.MeanAlertRaw || result.MeanAlert {
			t.Fatalf("unexpected mean alert at %s", result.Start)
		}

		// Low-traffic window (50 requests, 1 slow of 1000ms => 98% good, SLO target 99%).
		// Both raw p99 and raw ratio alert on this degradation.
		// However, symmetric traffic volume gating suppresses both when total < minEvents.
		if minute == 15 {
			if result.Total != 50 {
				t.Fatalf("expected 50 requests in low-traffic window, got %d", result.Total)
			}
			if result.SufficientTraffic {
				t.Fatalf("expected insufficient traffic in low-traffic window")
			}
			if !result.P99AlertRaw {
				t.Fatalf("expected raw p99 alert on 1s tail event at %s", result.Start)
			}
			if !result.RatioAlertRaw {
				t.Fatalf("expected raw ratio alert on 98%% SLI at %s", result.Start)
			}
			if result.P99Alert {
				t.Fatalf("expected gated p99 alert to be suppressed at %s", result.Start)
			}
			if result.RatioAlert {
				t.Fatalf("expected gated ratio alert to be suppressed at %s", result.Start)
			}
		}

		// True degradation under full traffic (1000 requests, 40 slow => 96% good, p99=1000ms).
		// Both raw and gated alerts fire across both strategies.
		if minute == 40 {
			if !result.SufficientTraffic {
				t.Fatalf("expected sufficient traffic at degradation window %s", result.Start)
			}
			if !result.P99AlertRaw || !result.P99Alert {
				t.Fatalf("expected p99 alerts during degradation at %s", result.Start)
			}
			if !result.RatioAlertRaw || !result.RatioAlert {
				t.Fatalf("expected ratio alerts during degradation at %s", result.Start)
			}
		}

		// Healthy full-traffic windows must not trigger alerts in either strategy.
		if minute != 15 && minute != 40 {
			if result.P99AlertRaw || result.P99Alert {
				t.Fatalf("unexpected p99 alert at %s", result.Start)
			}
			if result.RatioAlertRaw || result.RatioAlert {
				t.Fatalf("unexpected ratio alert at %s", result.Start)
			}
		}
	}
}

func TestEvaluateAlerts_EmptyWindowDoesNotPanic(t *testing.T) {
	// Case 1: nil or empty buckets slice
	res1 := EvaluateAlerts(nil, latencyThreshold, sloObjective, minimumEvents)
	if res1.HasData {
		t.Fatalf("expected HasData=false for nil buckets")
	}

	// Case 2: bucket slice with 0 requests (must not panic with divide-by-zero)
	res2 := EvaluateAlerts([]Bucket{
		{Timestamp: time.Now(), Requests: []Request{}},
		{Timestamp: time.Now().Add(time.Minute), Requests: nil},
	}, latencyThreshold, sloObjective, minimumEvents)
	if res2.HasData {
		t.Fatalf("expected HasData=false for empty request buckets")
	}
	if res2.Total != 0 {
		t.Fatalf("expected Total=0, got %d", res2.Total)
	}
}

func TestMetricSamples_InjectsMissingAndLateData(t *testing.T) {
	start := time.Date(2026, time.September, 8, 10, 0, 0, 0, time.UTC)
	buckets := GenerateWorkload(start, 60)
	samples := MetricSamples(buckets, 17, latencyThreshold)

	if len(samples) != 59 {
		t.Fatalf("expected 59 samples after omitting minute 17, got %d", len(samples))
	}

	foundLateSample := false
	for _, sample := range samples {
		if sample.Timestamp.Equal(start.Add(17 * time.Minute)) {
			t.Fatalf("expected minute 17 to be omitted")
		}
		if sample.Timestamp.Equal(start.Add(42 * time.Minute)) {
			if sample.ReceivedAt.Sub(sample.Timestamp) != 3*time.Minute {
				t.Fatalf("unexpected delay for minute 42: %s", sample.ReceivedAt.Sub(sample.Timestamp))
			}
			foundLateSample = true
		}
	}

	if !foundLateSample {
		t.Fatalf("expected late sample at minute 42")
	}
}
