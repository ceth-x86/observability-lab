package main

import (
	"encoding/json"
	"fmt"
	"time"

	"telemetrymodel/telemetrymodel"
)

func PrintBundle(stageTitle string, bundle SignalBundle) {
	fmt.Printf("\n================================================================\n")
	fmt.Printf("STAGE: %s\n", stageTitle)
	fmt.Printf("================================================================\n")
	printEnvelopeSummary("Span Envelope (Trace)", bundle.Span)
	printEnvelopeSummary("Log Envelope (Structured Log)", bundle.Log)
	printEnvelopeSummary("Metric Envelope (Time Series)", bundle.Metric)
}

func printEnvelopeSummary[T any](title string, env telemetrymodel.Envelope[T]) {
	fmt.Printf("\n--- %s ---\n", title)
	fmt.Printf("Signal:      %s\n", env.SignalType())
	fmt.Printf("Resource:    %s\n", env.Resource().Identity())
	fmt.Printf("Event Time:  %s\n", env.EventTime().Format(time.RFC3339Nano))
	if !env.IngestTime().IsZero() {
		fmt.Printf("Ingest Time: %s (lag: %s)\n",
			env.IngestTime().Format(time.RFC3339Nano),
			env.IngestTime().Sub(env.EventTime()),
		)
	}
	attrs := env.Attributes()
	if len(attrs) > 0 {
		b, _ := json.Marshal(attrs)
		fmt.Printf("Attributes:  %s\n", string(b))
	}
}
