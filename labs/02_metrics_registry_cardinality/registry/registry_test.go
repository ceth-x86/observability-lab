package registry_test

import (
	"errors"
	"math"
	"sync"
	"testing"

	metricsregistry "02_metrics_registry_cardinality/registry"
)

func TestRegistryExposition_Deterministic(t *testing.T) {
	var registry metricsregistry.Registry

	queueDepth, err := registry.RegisterGauge("queue_depth", "Queued work", "queue")
	if err != nil {
		t.Fatalf("register gauge: %v", err)
	}
	requests, err := registry.RegisterCounter(
		"http_requests_total",
		"Completed HTTP requests",
		"route",
		"method",
	)
	if err != nil {
		t.Fatalf("register counter: %v", err)
	}

	postRequests, err := requests.With(metricsregistry.Labels{
		"method": "POST",
		"route":  "/orders",
	})
	if err != nil {
		t.Fatalf("get POST counter: %v", err)
	}
	postRequests.Inc()

	getRequests, err := requests.With(metricsregistry.Labels{
		"route":  "/orders",
		"method": "GET",
	})
	if err != nil {
		t.Fatalf("get GET counter: %v", err)
	}
	if err := getRequests.Add(2); err != nil {
		t.Fatalf("add GET requests: %v", err)
	}

	paymentsQueue, err := queueDepth.With(metricsregistry.Labels{"queue": "payments"})
	if err != nil {
		t.Fatalf("get queue gauge: %v", err)
	}
	paymentsQueue.Set(7)

	want := "# HELP http_requests_total Completed HTTP requests\n" +
		"# TYPE http_requests_total counter\n" +
		"http_requests_total{method=\"GET\",route=\"/orders\"} 2\n" +
		"http_requests_total{method=\"POST\",route=\"/orders\"} 1\n" +
		"# HELP queue_depth Queued work\n" +
		"# TYPE queue_depth gauge\n" +
		"queue_depth{queue=\"payments\"} 7\n"
	if got := registry.Exposition(); got != want {
		t.Fatalf("unexpected exposition:\n%s\nwant:\n%s", got, want)
	}
}

func TestRegistryExposition_EscapesHelpAndLabels(t *testing.T) {
	registry := metricsregistry.NewRegistry()
	counterFamily, err := registry.RegisterCounter(
		"escaped_total",
		"first line\nsecond\\line",
		"label",
	)
	if err != nil {
		t.Fatalf("register counter: %v", err)
	}
	counter, err := counterFamily.With(metricsregistry.Labels{
		"label": "a\"b\\c\n",
	})
	if err != nil {
		t.Fatalf("get counter: %v", err)
	}
	counter.Inc()

	want := "# HELP escaped_total first line\\nsecond\\\\line\n" +
		"# TYPE escaped_total counter\n" +
		"escaped_total{label=\"a\\\"b\\\\c\\n\"} 1\n"
	if got := registry.Exposition(); got != want {
		t.Fatalf("unexpected exposition:\n%s\nwant:\n%s", got, want)
	}
}

func TestRegistryRejectsDuplicateRegistration(t *testing.T) {
	registry := metricsregistry.NewRegistry()
	if _, err := registry.RegisterCounter("requests_total", "", "route"); err != nil {
		t.Fatalf("register first metric: %v", err)
	}

	_, err := registry.RegisterGauge("requests_total", "", "route")
	if !errors.Is(err, metricsregistry.ErrDuplicateMetricRegistration) {
		t.Fatalf("duplicate registration error = %v", err)
	}
}

func TestMetricFamilyValidatesLabelContract(t *testing.T) {
	registry := metricsregistry.NewRegistry()
	requests, err := registry.RegisterCounter(
		"requests_total",
		"",
		"method",
		"route",
	)
	if err != nil {
		t.Fatalf("register metric: %v", err)
	}

	_, err = requests.With(metricsregistry.Labels{"method": "GET"})
	if !errors.Is(err, metricsregistry.ErrInvalidMetricLabelSet) {
		t.Fatalf("missing label error = %v", err)
	}

	_, err = requests.With(metricsregistry.Labels{
		"method": "GET",
		"route":  "/orders",
		"user":   "42",
	})
	if !errors.Is(err, metricsregistry.ErrInvalidMetricLabelSet) {
		t.Fatalf("extra label error = %v", err)
	}
}

func TestRegistryRejectsDuplicateLabelNames(t *testing.T) {
	registry := metricsregistry.NewRegistry()
	_, err := registry.RegisterCounter(
		"requests_total",
		"",
		"method",
		" method ",
	)
	if !errors.Is(err, metricsregistry.ErrDuplicateMetricLabelName) {
		t.Fatalf("duplicate label error = %v", err)
	}
}

func TestRegistryValidatesMetricAndLabelNames(t *testing.T) {
	registry := metricsregistry.NewRegistry()

	// Invalid metric names
	for _, badMetric := range []string{"bad\nname", "bad name", "123_starts_with_digit", "metric-with-dash", "metric.with.dot"} {
		_, err := registry.RegisterCounter(badMetric, "help", "route")
		if !errors.Is(err, metricsregistry.ErrInvalidMetricName) {
			t.Fatalf("expected ErrInvalidMetricName for %q, got %v", badMetric, err)
		}
	}

	// Invalid label names
	for _, badLabel := range []string{"bad\nlabel", "bad label", "bad-label", "123_starts_with_digit", "__reserved_prefix"} {
		_, err := registry.RegisterCounter("valid_metric", "help", badLabel)
		if !errors.Is(err, metricsregistry.ErrInvalidMetricLabelName) {
			t.Fatalf("expected ErrInvalidMetricLabelName for %q, got %v", badLabel, err)
		}
	}
}

func TestCounterZeroValueAndMonotonicity(t *testing.T) {
	var counter metricsregistry.Counter
	counter.Inc()
	if err := counter.Add(2); err != nil {
		t.Fatalf("add positive delta: %v", err)
	}
	if got := counter.Value(); got != 3 {
		t.Fatalf("counter value = %v, want 3", got)
	}

	for _, delta := range []float64{-1, math.NaN(), math.Inf(1)} {
		if err := counter.Add(delta); !errors.Is(err, metricsregistry.ErrInvalidCounterDelta) {
			t.Fatalf("counter.Add(%v) error = %v", delta, err)
		}
	}
	if got := counter.Value(); got != 3 {
		t.Fatalf("counter changed after invalid adds: %v", got)
	}
}

func TestCounterConcurrentUpdates(t *testing.T) {
	var counter metricsregistry.Counter
	const (
		workers    = 32
		iterations = 1000
	)

	var waitGroup sync.WaitGroup
	for range workers {
		waitGroup.Add(1)
		go func() {
			defer waitGroup.Done()
			for range iterations {
				counter.Inc()
			}
		}()
	}
	waitGroup.Wait()

	if got, want := counter.Value(), float64(workers*iterations); got != want {
		t.Fatalf("counter value = %v, want %v", got, want)
	}
}

func TestRegistryConcurrentSeriesCreationAndExposition(t *testing.T) {
	registry := metricsregistry.NewRegistry()
	requests, err := registry.RegisterCounter("requests_total", "", "worker")
	if err != nil {
		t.Fatalf("register metric: %v", err)
	}

	const (
		workers    = 32
		iterations = 100
	)
	errs := make(chan error, workers)
	var waitGroup sync.WaitGroup
	for worker := range workers {
		waitGroup.Add(1)
		go func() {
			defer waitGroup.Done()
			counter, err := requests.With(metricsregistry.Labels{
				"worker": string(rune('a' + worker)),
			})
			if err != nil {
				errs <- err
				return
			}
			for range iterations {
				counter.Inc()
			}
			registry.Exposition()
		}()
	}
	waitGroup.Wait()
	close(errs)

	for err := range errs {
		t.Errorf("concurrent update: %v", err)
	}
	if got := registry.SeriesCount(); got != workers {
		t.Fatalf("series count = %d, want %d", got, workers)
	}
}
