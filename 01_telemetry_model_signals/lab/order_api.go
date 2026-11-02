package main

import (
	"time"

	"telemetrymodel/telemetrymodel"
)

var apiResource = telemetrymodel.MustResource(
	"order-api",
	"checkout",
	"v1.4.2",
	"api-prod-pod-7f89d",
	"production",
	telemetrymodel.StringAttr("k8s.node.name", "worker-node-10"),
	telemetrymodel.StringAttr("region", "eu-central-1"),
)

// HandleOrderAPI simulates a synchronous HTTP order creation request.
// The request succeeds (202 Accepted) and enqueues an asynchronous payment task.
func HandleOrderAPI(ctx OrderContext, start time.Time) SignalBundle {
	const duration = 25 * time.Millisecond
	end := start.Add(duration)
	apiSpanID := "00f067aa0ba902b7"

	// 1. Trace: root server span for the HTTP endpoint
	spanPayload, _ := telemetrymodel.NewSpanPayload(
		ctx.TraceID,
		apiSpanID,
		"", // Root span: no parent
		"POST /v1/orders",
		telemetrymodel.SpanKindServer,
		start,
		end,
		telemetrymodel.StatusOk,
		"",
	)
	spanEnv, _ := telemetrymodel.NewSpanEnvelope(
		apiResource,
		end,
		spanPayload,
		telemetrymodel.StringAttr("http.method", "POST"),
		telemetrymodel.StringAttr("http.route", "/v1/orders"),
		telemetrymodel.Int64Attr("http.status_code", 202),
		telemetrymodel.StringAttr("order.id", ctx.OrderID),
		telemetrymodel.StringAttr("customer.id", ctx.CustomerID),
	)

	// 2. Log: INFO-level structured record linking trace and business entities
	logPayload, _ := telemetrymodel.NewLogPayload(
		telemetrymodel.LogLevelInfo,
		"order accepted and enqueued for payment processing",
	)
	logEnv, _ := telemetrymodel.NewLogEnvelope(
		apiResource,
		end,
		logPayload,
		telemetrymodel.StringAttr("trace_id", ctx.TraceID),
		telemetrymodel.StringAttr("span_id", apiSpanID),
		telemetrymodel.StringAttr("order.id", ctx.OrderID),
		telemetrymodel.StringAttr("customer.id", ctx.CustomerID),
		telemetrymodel.Float64Attr("duration_ms", 25.0),
	)

	// 3. Metric: request processing duration histogram data point.
	// Note: order_id and customer_id are intentionally omitted to prevent cardinality explosion.
	point, _ := telemetrymodel.NewMetricDataPoint(
		end,
		25.0,
		telemetrymodel.StringAttr("http.route", "/v1/orders"),
		telemetrymodel.StringAttr("http.status_code", "202"),
	)
	metricPayload, _ := telemetrymodel.NewMetricPayload(
		"http.server.duration_ms",
		telemetrymodel.MetricTypeHistogram,
		"ms",
		"HTTP server request processing duration",
		point,
	)
	metricEnv, _ := telemetrymodel.NewMetricEnvelope(
		apiResource,
		end,
		metricPayload,
	)

	return SignalBundle{
		Span:   spanEnv,
		Log:    logEnv,
		Metric: metricEnv,
	}
}
