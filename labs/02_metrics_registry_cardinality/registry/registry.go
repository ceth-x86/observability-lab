package registry

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"telemetrymodel/telemetrymodel"
)

var (
	ErrDuplicateMetricRegistration = errors.New("metric is already registered")
	ErrEmptyMetricLabelName        = errors.New("metric label name cannot be empty")
	ErrDuplicateMetricLabelName    = errors.New("metric label name is duplicated")
	ErrInvalidMetricName           = errors.New("metric name does not conform to exposition naming format")
	ErrInvalidMetricLabelName      = errors.New("metric label name does not conform to exposition naming format")
	ErrInvalidMetricLabelSet       = errors.New("metric label set does not match the family contract")
	ErrInvalidCounterDelta         = errors.New("counter delta must be finite and non-negative")
)

type Labels map[string]string

// Counter is a thread-safe, monotonically increasing counter backed by atomic operations.
type Counter struct {
	bits atomic.Uint64
}

func (c *Counter) Inc() {
	_ = c.Add(1)
}

func (c *Counter) Add(delta float64) error {
	if delta < 0 || math.IsNaN(delta) || math.IsInf(delta, 0) {
		return ErrInvalidCounterDelta
	}
	for {
		oldBits := c.bits.Load()
		newVal := math.Float64frombits(oldBits) + delta
		if c.bits.CompareAndSwap(oldBits, math.Float64bits(newVal)) {
			return nil
		}
	}
}

func (c *Counter) Value() float64 {
	return math.Float64frombits(c.bits.Load())
}

// Gauge is a thread-safe floating-point gauge backed by atomic operations.
type Gauge struct {
	bits atomic.Uint64
}

func (g *Gauge) Set(value float64) {
	g.bits.Store(math.Float64bits(value))
}

func (g *Gauge) Inc() {
	g.Add(1)
}

func (g *Gauge) Dec() {
	g.Add(-1)
}

func (g *Gauge) Add(delta float64) {
	for {
		oldBits := g.bits.Load()
		newVal := math.Float64frombits(oldBits) + delta
		if g.bits.CompareAndSwap(oldBits, math.Float64bits(newVal)) {
			return
		}
	}
}

func (g *Gauge) Sub(delta float64) {
	g.Add(-delta)
}

func (g *Gauge) Value() float64 {
	return math.Float64frombits(g.bits.Load())
}

type CounterFamily struct {
	family *metricFamily
}

func (f *CounterFamily) With(labels Labels) (*Counter, error) {
	series, err := f.family.getOrCreate(labels, func() metricValue {
		return &Counter{}
	})
	if err != nil {
		return nil, err
	}
	return series.value.(*Counter), nil
}

type GaugeFamily struct {
	family *metricFamily
}

func (f *GaugeFamily) With(labels Labels) (*Gauge, error) {
	series, err := f.family.getOrCreate(labels, func() metricValue {
		return &Gauge{}
	})
	if err != nil {
		return nil, err
	}
	return series.value.(*Gauge), nil
}

type Registry struct {
	mu       sync.RWMutex
	families map[string]*metricFamily
}

func NewRegistry() *Registry {
	return &Registry{families: make(map[string]*metricFamily)}
}

func (r *Registry) RegisterCounter(
	name string,
	description string,
	labelNames ...string,
) (*CounterFamily, error) {
	family, err := newMetricFamily(name, description, telemetrymodel.MetricTypeCounter, labelNames)
	if err != nil {
		return nil, err
	}
	if err := r.register(family); err != nil {
		return nil, err
	}
	return &CounterFamily{family: family}, nil
}

func (r *Registry) RegisterGauge(
	name string,
	description string,
	labelNames ...string,
) (*GaugeFamily, error) {
	family, err := newMetricFamily(name, description, telemetrymodel.MetricTypeGauge, labelNames)
	if err != nil {
		return nil, err
	}
	if err := r.register(family); err != nil {
		return nil, err
	}
	return &GaugeFamily{family: family}, nil
}

func (r *Registry) SeriesCount() int {
	families := r.registeredFamilies()
	total := 0
	for _, family := range families {
		total += family.seriesCount()
	}
	return total
}

// WriteExposition streams Prometheus text exposition format into an io.Writer using
// buffered I/O, avoiding large intermediate string allocations on high-cardinality series sets.
func (r *Registry) WriteExposition(w io.Writer) error {
	bw := bufio.NewWriter(w)

	families := r.registeredFamilies()
	sort.Slice(families, func(i, j int) bool {
		return families[i].name < families[j].name
	})

	for _, family := range families {
		snapshot := family.snapshot()
		if snapshot.description != "" {
			bw.WriteString("# HELP ")
			bw.WriteString(snapshot.name)
			bw.WriteByte(' ')
			writeEscapedHelpWriter(bw, snapshot.description)
			bw.WriteByte('\n')
		}
		bw.WriteString("# TYPE ")
		bw.WriteString(snapshot.name)
		bw.WriteByte(' ')
		bw.WriteString(expositionMetricType(snapshot.metricType))
		bw.WriteByte('\n')

		for _, series := range snapshot.series {
			bw.WriteString(snapshot.name)
			if len(snapshot.labelNames) > 0 {
				bw.WriteByte('{')
				for i, labelName := range snapshot.labelNames {
					if i > 0 {
						bw.WriteByte(',')
					}
					bw.WriteString(labelName)
					bw.WriteString("=\"")
					writeEscapedLabelValueWriter(bw, series.labels[labelName])
					bw.WriteByte('"')
				}
				bw.WriteByte('}')
			}
			bw.WriteByte(' ')
			bw.WriteString(formatMetricValue(series.value))
			bw.WriteByte('\n')
		}
	}
	return bw.Flush()
}

// Exposition formats metrics in Prometheus text exposition format as a string (convenience wrapper).
func (r *Registry) Exposition() string {
	var builder strings.Builder
	_ = r.WriteExposition(&builder)
	return builder.String()
}

func (r *Registry) register(family *metricFamily) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.families == nil {
		r.families = make(map[string]*metricFamily)
	}
	if _, exists := r.families[family.name]; exists {
		return fmt.Errorf("%w: %s", ErrDuplicateMetricRegistration, family.name)
	}
	r.families[family.name] = family
	return nil
}

func (r *Registry) registeredFamilies() []*metricFamily {
	r.mu.RLock()
	defer r.mu.RUnlock()
	families := make([]*metricFamily, 0, len(r.families))
	for _, family := range r.families {
		families = append(families, family)
	}
	return families
}

type metricValue interface {
	Value() float64
}

type metricSeries struct {
	labels Labels
	value  metricValue
}

type metricFamily struct {
	name        string
	description string
	metricType  telemetrymodel.MetricType
	labelNames  []string
	mu          sync.RWMutex
	series      map[string]*metricSeries
}

func isValidMetricName(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_' || c == ':' {
			continue
		}
		if i > 0 && (c >= '0' && c <= '9') {
			continue
		}
		return false
	}
	return true
}

func isValidLabelName(s string) bool {
	if s == "" || strings.HasPrefix(s, "__") {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_' {
			continue
		}
		if i > 0 && (c >= '0' && c <= '9') {
			continue
		}
		return false
	}
	return true
}

func newMetricFamily(
	name string,
	description string,
	metricType telemetrymodel.MetricType,
	labelNames []string,
) (*metricFamily, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, telemetrymodel.ErrEmptyMetricName
	}
	if !isValidMetricName(name) {
		return nil, fmt.Errorf("%w: %q", ErrInvalidMetricName, name)
	}
	if metricType != telemetrymodel.MetricTypeCounter && metricType != telemetrymodel.MetricTypeGauge {
		return nil, telemetrymodel.ErrInvalidMetricType
	}

	normalizedLabelNames := make([]string, len(labelNames))
	seen := make(map[string]struct{}, len(labelNames))
	for i, labelName := range labelNames {
		labelName = strings.TrimSpace(labelName)
		if labelName == "" {
			return nil, ErrEmptyMetricLabelName
		}
		if !isValidLabelName(labelName) {
			return nil, fmt.Errorf("%w: %q", ErrInvalidMetricLabelName, labelName)
		}
		if _, exists := seen[labelName]; exists {
			return nil, fmt.Errorf("%w: %s", ErrDuplicateMetricLabelName, labelName)
		}
		seen[labelName] = struct{}{}
		normalizedLabelNames[i] = labelName
	}
	sort.Strings(normalizedLabelNames)

	return &metricFamily{
		name:        name,
		description: strings.TrimSpace(description),
		metricType:  metricType,
		labelNames:  normalizedLabelNames,
		series:      make(map[string]*metricSeries),
	}, nil
}

func (f *metricFamily) getOrCreate(
	labels Labels,
	newValue func() metricValue,
) (*metricSeries, error) {
	// 1. Fast path: validate contract and build cache lookup key without allocating Labels map
	key, err := f.buildKey(labels)
	if err != nil {
		return nil, err
	}

	f.mu.RLock()
	series, exists := f.series[key]
	f.mu.RUnlock()
	if exists {
		return series, nil
	}

	// 2. Slow path: acquire exclusive lock when series is missing
	f.mu.Lock()
	defer f.mu.Unlock()
	if series, exists = f.series[key]; exists {
		return series, nil
	}

	// Copy labels only when instantiating a new series
	copiedLabels := make(Labels, len(f.labelNames))
	for _, labelName := range f.labelNames {
		copiedLabels[labelName] = labels[labelName]
	}

	series = &metricSeries{labels: copiedLabels, value: newValue()}
	f.series[key] = series
	return series, nil
}

// buildKey validates label contract and formats deterministic lookup key without heap map allocation.
func (f *metricFamily) buildKey(labels Labels) (string, error) {
	if len(labels) != len(f.labelNames) {
		return "", fmt.Errorf(
			"%w: expected %d labels, got %d",
			ErrInvalidMetricLabelSet,
			len(f.labelNames),
			len(labels),
		)
	}

	var key strings.Builder
	for _, labelName := range f.labelNames {
		value, exists := labels[labelName]
		if !exists {
			return "", fmt.Errorf("%w: missing %s", ErrInvalidMetricLabelSet, labelName)
		}
		key.WriteString(strconv.Itoa(len(value)))
		key.WriteByte(':')
		key.WriteString(value)
	}
	return key.String(), nil
}

func (f *metricFamily) seriesCount() int {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return len(f.series)
}

type metricFamilySnapshot struct {
	name        string
	description string
	metricType  telemetrymodel.MetricType
	labelNames  []string
	series      []metricSeriesSnapshot
}

type metricSeriesSnapshot struct {
	key    string
	labels Labels
	value  float64
}

func (f *metricFamily) snapshot() metricFamilySnapshot {
	f.mu.RLock()
	defer f.mu.RUnlock()

	series := make([]metricSeriesSnapshot, 0, len(f.series))
	for key, item := range f.series {
		series = append(series, metricSeriesSnapshot{
			key:    key,
			labels: item.labels,
			value:  item.value.Value(),
		})
	}
	sort.Slice(series, func(i, j int) bool {
		return series[i].key < series[j].key
	})

	labelNames := make([]string, len(f.labelNames))
	copy(labelNames, f.labelNames)
	return metricFamilySnapshot{
		name:        f.name,
		description: f.description,
		metricType:  f.metricType,
		labelNames:  labelNames,
		series:      series,
	}
}

func expositionMetricType(metricType telemetrymodel.MetricType) string {
	switch metricType {
	case telemetrymodel.MetricTypeCounter:
		return "counter"
	case telemetrymodel.MetricTypeGauge:
		return "gauge"
	default:
		return "unknown"
	}
}

func writeEscapedHelpWriter(bw *bufio.Writer, value string) {
	for _, character := range value {
		switch character {
		case '\\':
			bw.WriteString("\\\\")
		case '\n':
			bw.WriteString("\\n")
		default:
			bw.WriteRune(character)
		}
	}
}

func writeEscapedLabelValueWriter(bw *bufio.Writer, value string) {
	for _, character := range value {
		switch character {
		case '\\':
			bw.WriteString("\\\\")
		case '\n':
			bw.WriteString("\\n")
		case '"':
			bw.WriteString("\\\"")
		default:
			bw.WriteRune(character)
		}
	}
}

func formatMetricValue(value float64) string {
	switch {
	case math.IsNaN(value):
		return "NaN"
	case math.IsInf(value, 1):
		return "+Inf"
	case math.IsInf(value, -1):
		return "-Inf"
	default:
		return strconv.FormatFloat(value, 'g', -1, 64)
	}
}
