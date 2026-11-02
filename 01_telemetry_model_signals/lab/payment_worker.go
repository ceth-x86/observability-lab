package main

import (
	"time"

	"telemetrymodel/telemetrymodel"
)

var workerResource = telemetrymodel.MustResource(
	"payment-worker",
	"checkout",
	"v1.4.2",
	"worker-prod-pod-3a21c",
	"production",
	telemetrymodel.StringAttr("k8s.node.name", "worker-node-12"),
	telemetrymodel.StringAttr("region", "eu-central-1"),
)

// ProcessPaymentWorker simulates consuming a message from Kafka and encountering a payment gateway timeout.
func ProcessPaymentWorker(ctx OrderContext, parentSpanID string, start time.Time) SignalBundle {
	const duration = 40 * time.Millisecond
	end := start.Add(duration)
	workerSpanID := "5fb397be34d23b0f"

	// 1. Trace: child consumer span linked to the API server span
	spanPayload, _ := telemetrymodel.NewSpanPayload(
		ctx.TraceID,
		workerSpanID,
		parentSpanID, // Parent span from API
		"process_payment_job",
		telemetrymodel.SpanKindConsumer,
		start,
		end,
		telemetrymodel.StatusError,
		"payment gateway timeout: provider=stripe code=GATEWAY_TIMEOUT",
	)
	spanEnv, _ := telemetrymodel.NewSpanEnvelope(
		workerResource,
		end,
		spanPayload,
		telemetrymodel.StringAttr("messaging.system", "kafka"),
		telemetrymodel.StringAttr("messaging.destination", "order-events"),
		telemetrymodel.StringAttr("order.id", ctx.OrderID),
		telemetrymodel.StringAttr("customer.id", ctx.CustomerID),
	)

	// 2. Log: ERROR-level structured entry with error classification details
	logPayload, _ := telemetrymodel.NewLogPayload(
		telemetrymodel.LogLevelError,
		"payment transaction failed due to third-party timeout",
	)
	logEnv, _ := telemetrymodel.NewLogEnvelope(
		workerResource,
		end,
		logPayload,
		telemetrymodel.StringAttr("trace_id", ctx.TraceID),
		telemetrymodel.StringAttr("span_id", workerSpanID),
		telemetrymodel.StringAttr("order.id", ctx.OrderID),
		telemetrymodel.StringAttr("customer.id", ctx.CustomerID),
		telemetrymodel.StringAttr("error.kind", "GatewayTimeout"),
		telemetrymodel.StringAttr("error.message", "stripe gateway did not respond within 30000ms"),
	)

	// 3. Metric: worker job completion failure counter increment
	point, _ := telemetrymodel.NewMetricDataPoint(
		end,
		1.0,
		telemetrymodel.StringAttr("job.name", "process_payment_job"),
		telemetrymodel.StringAttr("status", "error"),
		telemetrymodel.StringAttr("error.code", "GATEWAY_TIMEOUT"),
	)
	metricPayload, _ := telemetrymodel.NewMetricPayload(
		"worker.jobs.completed_total",
		telemetrymodel.MetricTypeCounter,
		"jobs",
		"Number of worker jobs processed",
		point,
	)
	metricEnv, _ := telemetrymodel.NewMetricEnvelope(
		workerResource,
		end,
		metricPayload,
	)

	return SignalBundle{
		Span:   spanEnv,
		Log:    logEnv,
		Metric: metricEnv,
	}
}
