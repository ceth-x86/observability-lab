package registry_test

import (
	"fmt"
	"strconv"
	"testing"

	metricsregistry "02_metrics_registry_cardinality/registry"
)

func BenchmarkRegistryCardinality(b *testing.B) {
	for _, seriesCount := range []int{10, 100, 1000} {
		routes := make([]string, seriesCount)
		for i := range routes {
			routes[i] = fmt.Sprintf("/users/%d", i)
		}

		b.Run(strconv.Itoa(seriesCount), func(b *testing.B) {
			b.ReportAllocs()
			payloadBytes := 0
			for range b.N {
				registry := metricsregistry.NewRegistry()
				requests, err := registry.RegisterCounter(
					"http_requests_total",
					"Completed HTTP requests",
					"method",
					"route",
				)
				if err != nil {
					b.Fatalf("register counter: %v", err)
				}
				for _, route := range routes {
					counter, err := requests.With(metricsregistry.Labels{
						"method": "GET",
						"route":  route,
					})
					if err != nil {
						b.Fatalf("get counter: %v", err)
					}
					counter.Inc()
				}
				payloadBytes = len(registry.Exposition())
			}
			b.ReportMetric(float64(seriesCount), "series/op")
			b.ReportMetric(float64(payloadBytes), "payload_bytes/op")
		})
	}
}
