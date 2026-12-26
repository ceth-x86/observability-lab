package main

import (
	"fmt"
	"time"
)

func main() {
	fmt.Println("================================================================")
	fmt.Println("TELEMETRY MODEL LAB: API -> Worker Unified Signal Generation")
	fmt.Println("================================================================")

	// Cross-cutting business transaction context
	ctx := OrderContext{
		TraceID:    "4bf92f3577b34da6a3ce929d0e0e4736",
		OrderID:    "order_98214",
		CustomerID: "cust_404",
	}

	t0 := time.Now().UTC()

	// 1. HTTP API: Accept order, return 202 Accepted, and enqueue task
	apiSignals := HandleOrderAPI(ctx, t0)

	// 2. Worker: Dequeue message from Kafka (after 5ms queue delay) and hit gateway timeout
	queueWait := 5 * time.Millisecond
	workerStart := apiSignals.Span.EventTime().Add(queueWait)
	workerSignals := ProcessPaymentWorker(ctx, apiSignals.Span.Payload().SpanID(), workerStart)

	// 3. Telemetry Collector: Receive signals and assign IngestTime
	ingestLag := 2 * time.Millisecond
	ingestTime := workerSignals.Span.EventTime().Add(ingestLag)
	apiIngested := StampIngestTime(apiSignals, ingestTime)
	workerIngested := StampIngestTime(workerSignals, ingestTime)

	// 4. Output emitted envelopes
	PrintBundle("1. API Processing (order-api)", apiIngested)
	PrintBundle("2. Async Payment (payment-worker)", workerIngested)
}
