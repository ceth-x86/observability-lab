package telemetrymodel

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

var (
	ErrEmptyMetricName     = errors.New("metric name cannot be empty")
	ErrInvalidMetricType   = errors.New("invalid metric type")
	ErrEmptyMetricPoints   = errors.New("metric points cannot be empty")
	ErrZeroPointTimestamp  = errors.New("metric data point timestamp cannot be zero")
)

type MetricType int

const (
	MetricTypeCounter MetricType = iota + 1
	MetricTypeGauge
	MetricTypeHistogram
)

func (m MetricType) String() string {
	switch m {
	case MetricTypeCounter:
		return "COUNTER"
	case MetricTypeGauge:
		return "GAUGE"
	case MetricTypeHistogram:
		return "HISTOGRAM"
	default:
		return "UNKNOWN"
	}
}

type MetricDataPoint struct {
	Timestamp  time.Time
	Value      float64
	Attributes AttributeMap
}

func NewMetricDataPoint(ts time.Time, val float64, attrs ...Attribute) (MetricDataPoint, error) {
	if ts.IsZero() {
		return MetricDataPoint{}, ErrZeroPointTimestamp
	}
	return MetricDataPoint{
		Timestamp:  ts,
		Value:      val,
		Attributes: AttributesToMap(attrs),
	}, nil
}

type MetricPayload struct {
	name        string
	metricType  MetricType
	unit        string
	description string
	dataPoints  []MetricDataPoint
	initialized bool
}

func NewMetricPayload(
	name string,
	mType MetricType,
	unit string,
	description string,
	points ...MetricDataPoint,
) (MetricPayload, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return MetricPayload{}, ErrEmptyMetricName
	}
	if mType < MetricTypeCounter || mType > MetricTypeHistogram {
		return MetricPayload{}, ErrInvalidMetricType
	}
	if len(points) == 0 {
		return MetricPayload{}, ErrEmptyMetricPoints
	}
	for i, pt := range points {
		if pt.Timestamp.IsZero() {
			return MetricPayload{}, fmt.Errorf("point %d: %w", i, ErrZeroPointTimestamp)
		}
	}

	pts := make([]MetricDataPoint, len(points))
	for i, pt := range points {
		var copiedAttrs AttributeMap
		if pt.Attributes != nil {
			copiedAttrs = make(AttributeMap, len(pt.Attributes))
			for k, v := range pt.Attributes {
				copiedAttrs[k] = v
			}
		}
		pts[i] = MetricDataPoint{
			Timestamp:  pt.Timestamp,
			Value:      pt.Value,
			Attributes: copiedAttrs,
		}
	}

	return MetricPayload{
		name:        name,
		metricType:  mType,
		unit:        strings.TrimSpace(unit),
		description: strings.TrimSpace(description),
		dataPoints:  pts,
		initialized: true,
	}, nil
}

func (m MetricPayload) IsValid() bool {
	return m.initialized && m.name != "" && len(m.dataPoints) > 0
}

func (m MetricPayload) Name() string {
	return m.name
}

func (m MetricPayload) MetricType() MetricType {
	return m.metricType
}

func (m MetricPayload) Unit() string {
	return m.unit
}

func (m MetricPayload) Description() string {
	return m.description
}

func (m MetricPayload) DataPoints() []MetricDataPoint {
	pts := make([]MetricDataPoint, len(m.dataPoints))
	for i, pt := range m.dataPoints {
		var copiedAttrs AttributeMap
		if pt.Attributes != nil {
			copiedAttrs = make(AttributeMap, len(pt.Attributes))
			for k, v := range pt.Attributes {
				copiedAttrs[k] = v
			}
		}
		pts[i] = MetricDataPoint{
			Timestamp:  pt.Timestamp,
			Value:      pt.Value,
			Attributes: copiedAttrs,
		}
	}
	return pts
}
