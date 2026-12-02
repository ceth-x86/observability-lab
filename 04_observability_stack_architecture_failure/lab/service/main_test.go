package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

func TestChainAndFailureEvidence(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	provider := trace.NewTracerProvider(trace.WithSpanProcessor(recorder))
	t.Cleanup(func() { _ = provider.Shutdown(t.Context()) })
	var services []*service
	downstream := ""
	for _, name := range []string{"inventory", "orders", "gateway"} {
		s, err := newService(name, downstream, provider.Tracer("test"))
		if err != nil {
			t.Fatal(err)
		}
		services = append(services, s)
		server := httptest.NewServer(s.routes())
		t.Cleanup(server.Close)
		downstream = server.URL
	}
	for _, fault := range []bool{false, true} {
		req, err := http.NewRequest(http.MethodGet, downstream+"/work", nil)
		if err != nil {
			t.Fatal(err)
		}
		if fault {
			req.Header.Set("X-Lab-Fault", "inventory")
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		want := http.StatusOK
		if fault {
			want = http.StatusServiceUnavailable
		}
		if resp.StatusCode != want {
			t.Fatalf("status=%d want=%d", resp.StatusCode, want)
		}
	}
	spans := recorder.Ended()
	if len(spans) != 10 {
		t.Fatalf("got %d spans; want 5 per request", len(spans))
	}
	for _, s := range services {
		if s.requests.Value() != 2 || s.failures.Value() != 1 {
			t.Fatal("incorrect counters")
		}
	}
	for _, group := range [][]trace.ReadOnlySpan{spans[:5], spans[5:]} {
		rootCount := 0
		for _, span := range group {
			if span.SpanContext().TraceID() != group[0].SpanContext().TraceID() {
				t.Fatal("broken trace propagation")
			}
			if !span.Parent().IsValid() {
				rootCount++
			}
		}
		if rootCount != 1 {
			t.Fatalf("roots=%d", rootCount)
		}
	}
	found := false
	for _, span := range spans {
		if strings.Contains(span.Status().Description, "stock index corruption") {
			found = true
		}
	}
	if !found {
		t.Fatal("trace missing root cause")
	}
}
