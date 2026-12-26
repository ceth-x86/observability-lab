package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"

	metrics "02_metrics_registry_cardinality/registry"
)

type service struct {
	name, downstream                          string
	client                                    *http.Client
	tracer                                    trace.Tracer
	registry                                  *metrics.Registry
	requests, failures, seconds, exportErrors *metrics.Counter
}

func newService(name, downstream string, tracer trace.Tracer) (*service, error) {
	s := &service{name: name, downstream: downstream, tracer: tracer, client: &http.Client{Timeout: 2 * time.Second}, registry: metrics.NewRegistry()}
	for _, m := range []struct {
		name, help string
		target     **metrics.Counter
	}{
		{"lab_requests_total", "Completed application requests", &s.requests},
		{"lab_errors_total", "Failed application requests", &s.failures},
		{"lab_request_duration_seconds_total", "Cumulative application request duration", &s.seconds},
		{"lab_export_errors_total", "OTel SDK export errors; no event detail retained", &s.exportErrors},
	} {
		f, err := s.registry.RegisterCounter(m.name, m.help)
		if err != nil {
			return nil, err
		}
		*m.target, err = f.With(nil)
		if err != nil {
			return nil, err
		}
	}
	return s, nil
}

func (s *service) routes() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
	m.HandleFunc("GET /metrics", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; version=0.0.4")
		fmt.Fprint(w, s.registry.Exposition())
	})
	m.HandleFunc("GET /work", s.work)
	return m
}

func (s *service) work(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	ctx := propagation.TraceContext{}.Extract(r.Context(), propagation.HeaderCarrier(r.Header))
	ctx, span := s.tracer.Start(ctx, s.name+" /work", trace.WithSpanKind(trace.SpanKindServer))
	defer span.End()
	defer func() { s.requests.Inc(); _ = s.seconds.Add(time.Since(start).Seconds()) }()
	w.Header().Set("X-Trace-ID", span.SpanContext().TraceID().String())
	var err error
	if s.downstream != "" {
		err = s.call(ctx, r.Header.Get("X-Lab-Fault"))
	} else if r.Header.Get("X-Lab-Fault") == "inventory" {
		err = errors.New("inventory reservation failed: synthetic stock index corruption")
	}
	if err != nil {
		s.failures.Inc()
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		http.Error(w, "application operation failed", http.StatusServiceUnavailable)
		return
	}
	fmt.Fprintln(w, "ok")
}

func (s *service) call(ctx context.Context, fault string) error {
	ctx, span := s.tracer.Start(ctx, "GET downstream /work", trace.WithSpanKind(trace.SpanKindClient))
	defer span.End()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.downstream+"/work", nil)
	if err != nil {
		return err
	}
	req.Header.Set("X-Lab-Fault", fault)
	propagation.TraceContext{}.Inject(ctx, propagation.HeaderCarrier(req.Header))
	resp, err := s.client.Do(req)
	if err == nil {
		defer resp.Body.Close()
		_, err = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		if resp.StatusCode != http.StatusOK {
			err = fmt.Errorf("downstream returned HTTP %d", resp.StatusCode)
		}
	}
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
	}
	return err
}

func run() error {
	name := os.Getenv("SERVICE_NAME")
	if name == "" {
		return errors.New("SERVICE_NAME is required")
	}
	exporter, err := otlptracehttp.New(context.Background(), otlptracehttp.WithTimeout(2*time.Second), otlptracehttp.WithRetry(otlptracehttp.RetryConfig{Enabled: false}))
	if err != nil {
		return err
	}
	tp := sdktrace.NewTracerProvider(
		sdktrace.WithResource(resource.NewSchemaless(attribute.String("service.name", name), attribute.String("service.version", "lab04-v1"))),
		sdktrace.WithSampler(sdktrace.AlwaysSample()),
		sdktrace.WithBatcher(exporter, sdktrace.WithMaxQueueSize(2048), sdktrace.WithMaxExportBatchSize(512), sdktrace.WithBatchTimeout(time.Second), sdktrace.WithExportTimeout(2*time.Second)),
	)
	s, err := newService(name, os.Getenv("DOWNSTREAM_URL"), tp.Tracer("lab04"))
	if err != nil {
		return err
	}
	otel.SetErrorHandler(otel.ErrorHandlerFunc(func(error) { s.exportErrors.Inc() }))
	server := &http.Server{Addr: ":8080", Handler: s.routes(), ReadHeaderTimeout: 3 * time.Second, WriteTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	done := make(chan error, 1)
	go func() { done <- server.ListenAndServe() }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return errors.Join(server.Shutdown(shutdown), tp.Shutdown(shutdown))
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
