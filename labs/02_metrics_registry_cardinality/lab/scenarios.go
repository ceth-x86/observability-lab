package main

import (
	"fmt"
	"strconv"

	"02_metrics_registry_cardinality/registry"
)

type Scenario struct {
	Name        string
	Description string
	LabelNames  []string
	LabelsFor   func(int) registry.Labels
}

func DefaultScenarios() []Scenario {
	methods := []string{"GET", "POST", "PUT", "DELETE"}
	routes := []string{
		"/users/:id",
		"/orders/:id",
		"/products/:id",
		"/payments/:id",
		"/carts/:id",
		"/sessions/:id",
		"/search",
		"/health",
		"/login",
		"/logout",
	}
	statusGroups := []string{"1xx", "2xx", "3xx", "4xx", "5xx"}

	return []Scenario{
		{
			Name:        "bounded_route",
			Description: "Safe bounded contract: normalized route template, method, status group",
			LabelNames:  []string{"method", "route", "status_group"},
			LabelsFor: func(i int) registry.Labels {
				return registry.Labels{
					"method":       methods[i%len(methods)],
					"route":        routes[(i/len(methods))%len(routes)],
					"status_group": statusGroups[(i/(len(methods)*len(routes)))%len(statusGroups)],
				}
			},
		},
		{
			Name:        "raw_path",
			Description: "Unsafe dimension: raw URL containing unparameterized entity IDs",
			LabelNames:  []string{"method", "raw_path", "status_group"},
			LabelsFor: func(i int) registry.Labels {
				return registry.Labels{
					"method":       methods[i%len(methods)],
					"raw_path":     "/users/" + strconv.Itoa(i) + "/orders/" + strconv.Itoa(i*10),
					"status_group": statusGroups[i%len(statusGroups)],
				}
			},
		},
		{
			Name:        "user_id",
			Description: "Unsafe dimension: high-cardinality end-user identifier",
			LabelNames:  []string{"method", "route", "user_id"},
			LabelsFor: func(i int) registry.Labels {
				return registry.Labels{
					"method":  methods[i%len(methods)],
					"route":   routes[(i/len(methods))%len(routes)],
					"user_id": "user-" + strconv.Itoa(i/len(methods)),
				}
			},
		},
		{
			Name:        "customer_and_raw_path",
			Description: "Unbounded Cartesian product: tenant ID combined with raw URL path",
			LabelNames:  []string{"customer_id", "method", "raw_path"},
			LabelsFor: func(i int) registry.Labels {
				return registry.Labels{
					"customer_id": "customer-" + strconv.Itoa(i/2),
					"method":      methods[i%len(methods)],
					"raw_path":    fmt.Sprintf("/customers/%d/orders/%d", i/2, i),
				}
			},
		},
	}
}
