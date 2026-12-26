package main

import (
	"time"
)

// StampIngestTime simulates telemetry collector ingestion (e.g., OpenTelemetry Collector)
// by recording the arrival time (IngestTime) alongside the original EventTime.
func StampIngestTime(bundle SignalBundle, ingestTime time.Time) SignalBundle {
	spanEnv, _ := bundle.Span.WithIngestTime(ingestTime)
	logEnv, _ := bundle.Log.WithIngestTime(ingestTime)
	metricEnv, _ := bundle.Metric.WithIngestTime(ingestTime)

	return SignalBundle{
		Span:   spanEnv,
		Log:    logEnv,
		Metric: metricEnv,
	}
}
