package telemetrymodel

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

var (
	ErrEmptyTraceID    = errors.New("trace ID cannot be empty")
	ErrEmptySpanID     = errors.New("span ID cannot be empty")
	ErrEmptySpanName   = errors.New("span name cannot be empty")
	ErrInvalidSpanTime = errors.New("span end time cannot be before start time")
	ErrZeroSpanStart   = errors.New("span start time cannot be zero")
)

type SpanKind int

const (
	SpanKindInternal SpanKind = iota + 1
	SpanKindServer
	SpanKindClient
	SpanKindProducer
	SpanKindConsumer
)

func (k SpanKind) String() string {
	switch k {
	case SpanKindInternal:
		return "INTERNAL"
	case SpanKindServer:
		return "SERVER"
	case SpanKindClient:
		return "CLIENT"
	case SpanKindProducer:
		return "PRODUCER"
	case SpanKindConsumer:
		return "CONSUMER"
	default:
		return "UNKNOWN"
	}
}

type StatusCode int

const (
	StatusUnset StatusCode = iota
	StatusOk
	StatusError
)

func (s StatusCode) String() string {
	switch s {
	case StatusUnset:
		return "UNSET"
	case StatusOk:
		return "OK"
	case StatusError:
		return "ERROR"
	default:
		return "UNKNOWN"
	}
}

type SpanPayload struct {
	traceID       string
	spanID        string
	parentSpanID  string
	name          string
	kind          SpanKind
	startTime     time.Time
	endTime       time.Time
	statusCode    StatusCode
	statusMessage string
	initialized   bool
}

func NewSpanPayload(
	traceID string,
	spanID string,
	parentSpanID string,
	name string,
	kind SpanKind,
	start time.Time,
	end time.Time,
	code StatusCode,
	statusMessage string,
) (SpanPayload, error) {
	traceID = strings.TrimSpace(traceID)
	if traceID == "" {
		return SpanPayload{}, ErrEmptyTraceID
	}
	spanID = strings.TrimSpace(spanID)
	if spanID == "" {
		return SpanPayload{}, ErrEmptySpanID
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return SpanPayload{}, ErrEmptySpanName
	}
	if start.IsZero() {
		return SpanPayload{}, ErrZeroSpanStart
	}
	if !end.IsZero() && end.Before(start) {
		return SpanPayload{}, ErrInvalidSpanTime
	}

	return SpanPayload{
		traceID:       traceID,
		spanID:        spanID,
		parentSpanID:  strings.TrimSpace(parentSpanID),
		name:          name,
		kind:          kind,
		startTime:     start,
		endTime:       end,
		statusCode:    code,
		statusMessage: statusMessage,
		initialized:   true,
	}, nil
}

func (s SpanPayload) IsValid() bool {
	return s.initialized && s.traceID != "" && s.spanID != "" && s.name != "" && !s.startTime.IsZero()
}

func (s SpanPayload) TraceID() string {
	return s.traceID
}

func (s SpanPayload) SpanID() string {
	return s.spanID
}

func (s SpanPayload) ParentSpanID() string {
	return s.parentSpanID
}

func (s SpanPayload) Name() string {
	return s.name
}

func (s SpanPayload) Kind() SpanKind {
	return s.kind
}

func (s SpanPayload) StartTime() time.Time {
	return s.startTime
}

func (s SpanPayload) EndTime() time.Time {
	return s.endTime
}

func (s SpanPayload) Duration() time.Duration {
	if s.endTime.IsZero() {
		return 0
	}
	return s.endTime.Sub(s.startTime)
}

func (s SpanPayload) StatusCode() StatusCode {
	return s.statusCode
}

func (s SpanPayload) StatusMessage() string {
	return s.statusMessage
}

func (s SpanPayload) Identity() string {
	if !s.IsValid() {
		return "<invalid-span>"
	}
	parent := "root"
	if s.parentSpanID != "" {
		parent = s.parentSpanID
	}
	return fmt.Sprintf("trace=%s span=%s (parent=%s)", s.traceID, s.spanID, parent)
}
