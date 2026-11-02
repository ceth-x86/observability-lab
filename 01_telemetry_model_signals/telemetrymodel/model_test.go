package telemetrymodel_test

import (
	"testing"
	"time"

	"telemetrymodel/telemetrymodel"
)

func TestResourceConstructor(t *testing.T) {
	// Should fail on empty service name
	_, err := telemetrymodel.NewResource("", "checkout", "v1.0", "inst-1", "prod")
	if err == nil {
		t.Fatalf("expected error on empty service name, got nil")
	}

	// Should fail on empty instance ID
	_, err = telemetrymodel.NewResource("orders-api", "checkout", "v1.0", "", "prod")
	if err == nil {
		t.Fatalf("expected error on empty instance ID, got nil")
	}

	// Should fail on empty environment
	_, err = telemetrymodel.NewResource("orders-api", "checkout", "v1.0", "inst-1", "")
	if err == nil {
		t.Fatalf("expected error on empty environment, got nil")
	}

	// Should succeed on valid params
	res, err := telemetrymodel.NewResource(
		"orders-api",
		"checkout",
		"v1.0",
		"inst-1",
		"prod",
		telemetrymodel.StringAttr("host.name", "srv-01"),
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	expectedID := "checkout/orders-api[inst-1]@prod (v=v1.0)"
	if res.Identity() != expectedID {
		t.Fatalf("expected %s, got %s", expectedID, res.Identity())
	}
}

func TestSignalEnvelopeValidation(t *testing.T) {
	now := time.Now()
	validRes, err := telemetrymodel.NewResource("orders-api", "checkout", "v1.0", "inst-1", "prod")
	if err != nil {
		t.Fatalf("failed to create resource: %v", err)
	}

	logPayload, err := telemetrymodel.NewLogPayload(telemetrymodel.LogLevelInfo, "request processed")
	if err != nil {
		t.Fatalf("failed to create log payload: %v", err)
	}

	// Empty resource
	_, err = telemetrymodel.NewLogEnvelope(telemetrymodel.Resource{}, now, logPayload)
	if err != telemetrymodel.ErrInvalidResource {
		t.Fatalf("expected ErrInvalidResource, got %v", err)
	}

	// Zero event time
	_, err = telemetrymodel.NewLogEnvelope(validRes, time.Time{}, logPayload)
	if err != telemetrymodel.ErrZeroEventTime {
		t.Fatalf("expected ErrZeroEventTime, got %v", err)
	}

	// Valid envelope
	env, err := telemetrymodel.NewLogEnvelope(validRes, now, logPayload, telemetrymodel.StringAttr("req.id", "123"))
	if err != nil {
		t.Fatalf("unexpected error creating envelope: %v", err)
	}

	// Ingest before event time
	_, err = env.WithIngestTime(now.Add(-1 * time.Second))
	if err != telemetrymodel.ErrIngestBeforeEvent {
		t.Fatalf("expected ErrIngestBeforeEvent, got %v", err)
	}

	// Valid ingest time
	envWithIngest, err := env.WithIngestTime(now.Add(10 * time.Millisecond))
	if err != nil {
		t.Fatalf("unexpected error setting ingest time: %v", err)
	}
	if envWithIngest.IngestTime().Before(envWithIngest.EventTime()) {
		t.Fatalf("ingest time should not be before event time")
	}
}

func TestSpanConstructor(t *testing.T) {
	now := time.Now()

	// End before start
	_, err := telemetrymodel.NewSpanPayload("t1", "s1", "", "HTTP GET /orders", telemetrymodel.SpanKindServer, now, now.Add(-1*time.Minute), telemetrymodel.StatusOk, "")
	if err != telemetrymodel.ErrInvalidSpanTime {
		t.Fatalf("expected ErrInvalidSpanTime, got %v", err)
	}

	// Empty trace ID
	_, err = telemetrymodel.NewSpanPayload("", "s1", "", "HTTP GET /orders", telemetrymodel.SpanKindServer, now, now.Add(time.Second), telemetrymodel.StatusOk, "")
	if err != telemetrymodel.ErrEmptyTraceID {
		t.Fatalf("expected ErrEmptyTraceID, got %v", err)
	}
}

func TestMetricConstructor(t *testing.T) {
	now := time.Now()
	pt, err := telemetrymodel.NewMetricDataPoint(now, 42.0, telemetrymodel.StringAttr("route", "/orders"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Empty name
	_, err = telemetrymodel.NewMetricPayload("", telemetrymodel.MetricTypeCounter, "requests", "total requests", pt)
	if err == nil {
		t.Fatalf("expected error on empty metric name")
	}

	// No data points
	_, err = telemetrymodel.NewMetricPayload("http_requests_total", telemetrymodel.MetricTypeCounter, "requests", "total requests")
	if err == nil {
		t.Fatalf("expected error on empty points")
	}
}

func TestMetricPayload_Immutability(t *testing.T) {
	now := time.Now()
	pt, err := telemetrymodel.NewMetricDataPoint(now, 100.0, telemetrymodel.StringAttr("env", "prod"))
	if err != nil {
		t.Fatalf("failed to create data point: %v", err)
	}

	payload, err := telemetrymodel.NewMetricPayload("test_metric", telemetrymodel.MetricTypeCounter, "1", "test", pt)
	if err != nil {
		t.Fatalf("failed to create metric payload: %v", err)
	}

	// 1. Mutate the original data point attribute map
	pt.Attributes["env"] = telemetrymodel.StringValue("mutated-external")
	pts := payload.DataPoints()
	if pts[0].Attributes["env"].String() != "prod" {
		t.Fatalf("payload was mutated by external change to input point: got %v, want prod", pts[0].Attributes["env"])
	}

	// 2. Mutate the attribute map returned by DataPoints()
	pts[0].Attributes["env"] = telemetrymodel.StringValue("mutated-getter")
	freshPts := payload.DataPoints()
	if freshPts[0].Attributes["env"].String() != "prod" {
		t.Fatalf("payload was mutated via DataPoints() return value: got %v, want prod", freshPts[0].Attributes["env"])
	}
}
