package telemetrymodel

import (
	"errors"
	"fmt"
	"time"
)

var (
	ErrInvalidResource     = errors.New("resource must be valid and initialized")
	ErrZeroEventTime       = errors.New("event time cannot be zero")
	ErrIngestBeforeEvent   = errors.New("ingest time cannot be earlier than event time")
	ErrInvalidPayload      = errors.New("payload is invalid or uninitialized")
	ErrInvalidSignalType   = errors.New("invalid signal type")
)

type SignalType int

const (
	SignalTypeMetric SignalType = iota + 1
	SignalTypeLog
	SignalTypeSpan
)

func (s SignalType) String() string {
	switch s {
	case SignalTypeMetric:
		return "METRIC"
	case SignalTypeLog:
		return "LOG"
	case SignalTypeSpan:
		return "SPAN"
	default:
		return "UNKNOWN"
	}
}

// Envelope wraps any telemetry signal with resource, temporal context, and signal attributes.
type Envelope[T any] struct {
	signalType SignalType
	resource   Resource
	eventTime  time.Time
	ingestTime time.Time
	attributes AttributeMap
	payload    T
}

func (e Envelope[T]) SignalType() SignalType {
	return e.signalType
}

func (e Envelope[T]) Resource() Resource {
	return e.resource
}

func (e Envelope[T]) EventTime() time.Time {
	return e.eventTime
}

func (e Envelope[T]) IngestTime() time.Time {
	return e.ingestTime
}

func (e Envelope[T]) Attributes() AttributeMap {
	copied := make(AttributeMap, len(e.attributes))
	for k, v := range e.attributes {
		copied[k] = v
	}
	return copied
}

func (e Envelope[T]) Payload() T {
	return e.payload
}

// WithIngestTime stamps the time when telemetry collector ingested the signal.
func (e Envelope[T]) WithIngestTime(ingest time.Time) (Envelope[T], error) {
	if ingest.Before(e.eventTime) {
		return Envelope[T]{}, ErrIngestBeforeEvent
	}
	res := e
	res.ingestTime = ingest
	return res, nil
}

// Strict constructors forbidding ambiguous identity

func NewMetricEnvelope(
	resource Resource,
	eventTime time.Time,
	payload MetricPayload,
	attrs ...Attribute,
) (Envelope[MetricPayload], error) {
	if !resource.IsValid() {
		return Envelope[MetricPayload]{}, ErrInvalidResource
	}
	if eventTime.IsZero() {
		return Envelope[MetricPayload]{}, ErrZeroEventTime
	}
	if !payload.IsValid() {
		return Envelope[MetricPayload]{}, ErrInvalidPayload
	}

	return Envelope[MetricPayload]{
		signalType: SignalTypeMetric,
		resource:   resource,
		eventTime:  eventTime,
		attributes: AttributesToMap(attrs),
		payload:    payload,
	}, nil
}

func NewLogEnvelope(
	resource Resource,
	eventTime time.Time,
	payload LogPayload,
	attrs ...Attribute,
) (Envelope[LogPayload], error) {
	if !resource.IsValid() {
		return Envelope[LogPayload]{}, ErrInvalidResource
	}
	if eventTime.IsZero() {
		return Envelope[LogPayload]{}, ErrZeroEventTime
	}
	if !payload.IsValid() {
		return Envelope[LogPayload]{}, ErrInvalidPayload
	}

	return Envelope[LogPayload]{
		signalType: SignalTypeLog,
		resource:   resource,
		eventTime:  eventTime,
		attributes: AttributesToMap(attrs),
		payload:    payload,
	}, nil
}

func NewSpanEnvelope(
	resource Resource,
	eventTime time.Time,
	payload SpanPayload,
	attrs ...Attribute,
) (Envelope[SpanPayload], error) {
	if !resource.IsValid() {
		return Envelope[SpanPayload]{}, ErrInvalidResource
	}
	if eventTime.IsZero() {
		return Envelope[SpanPayload]{}, ErrZeroEventTime
	}
	if !payload.IsValid() {
		return Envelope[SpanPayload]{}, ErrInvalidPayload
	}

	return Envelope[SpanPayload]{
		signalType: SignalTypeSpan,
		resource:   resource,
		eventTime:  eventTime,
		attributes: AttributesToMap(attrs),
		payload:    payload,
	}, nil
}

func (e Envelope[T]) String() string {
	ingestStr := "none"
	if !e.ingestTime.IsZero() {
		ingestStr = e.ingestTime.Format(time.RFC3339Nano)
	}
	return fmt.Sprintf("[%s] resource=%s event_time=%s ingest_time=%s attrs=%d",
		e.signalType,
		e.resource.Identity(),
		e.eventTime.Format(time.RFC3339Nano),
		ingestStr,
		len(e.attributes),
	)
}
