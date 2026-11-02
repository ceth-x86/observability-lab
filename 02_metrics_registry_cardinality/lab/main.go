package main

import (
	"fmt"
	"os"
)

func main() {
	const requests = 10_000
	scenarios := DefaultScenarios()
	results := make([]Measurement, 0, len(scenarios))

	for _, sc := range scenarios {
		m, err := RunScenario(sc, requests)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error running scenario %s: %v\n", sc.Name, err)
			os.Exit(1)
		}
		results = append(results, m)
	}

	PrintReport(results)
}
