package main

import (
	"telemetrymodel/telemetrymodel"
)

// OrderContext holds cross-cutting identifiers for a business transaction.
type OrderContext struct {
	TraceID    string
	OrderID    string
	CustomerID string
}

// SignalBundle groups the three fundamental telemetry signals emitted
// during a single stage of operation processing.
type SignalBundle struct {
	Span   telemetrymodel.Envelope[telemetrymodel.SpanPayload]
	Log    telemetrymodel.Envelope[telemetrymodel.LogPayload]
	Metric telemetrymodel.Envelope[telemetrymodel.MetricPayload]
}
