package metrics

import (
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
)

type Metrics struct {
	mu         sync.Mutex
	appName    string
	deviceName string
	counters   map[string]*prometheus.CounterVec
	gauges     map[string]*prometheus.GaugeVec
	schemas    map[string]string
	registry   *prometheus.Registry
}

func New(appName, deviceName string) *Metrics {
	reg := prometheus.NewRegistry()
	reg.MustRegister(collectors.NewGoCollector())
	reg.MustRegister(collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))
	return &Metrics{
		appName:    appName,
		deviceName: deviceName,
		counters:   make(map[string]*prometheus.CounterVec),
		gauges:     make(map[string]*prometheus.GaugeVec),
		schemas:    make(map[string]string),
		registry:   reg,
	}
}

func (m *Metrics) Registry() *prometheus.Registry { return m.registry }

func (m *Metrics) getNormalizedMetricTags(tags map[string]string) (map[string]string, error) {
	metricTags := map[string]string{"application": m.appName, "device": m.deviceName}
	for key, value := range metricTags {
		if value == "" {
			return nil, fmt.Errorf("empty label %s", key)
		}
	}
	for key, value := range tags {
		if key == "" || value == "" {
			return nil, fmt.Errorf("empty label key or value for %q", key)
		}
		metricTags[key] = value
	}
	return metricTags, nil
}

func (m *Metrics) PostMetric(name string, value *float64, tags map[string]string) map[string]string {
	if name == "" {
		panic("no metric name specified")
	}
	metricTags, err := m.getNormalizedMetricTags(tags)
	if err != nil {
		slog.Error("Cannot create metric object", "metric_name", name, "err", err)
		return map[string]string{}
	}
	schema := strings.Join(labelNames(metricTags), ",")
	m.mu.Lock()
	defer m.mu.Unlock()
	if existing, ok := m.schemas[name]; ok && existing != schema {
		slog.Error("Metric label schema changed", "metric_name", name, "existing", existing, "new", schema)
		return map[string]string{}
	}
	m.schemas[name] = schema
	if value == nil {
		c, ok := m.counters[name]
		if !ok {
			c = prometheus.NewCounterVec(prometheus.CounterOpts{Name: name}, labelNames(metricTags))
			if err := m.registry.Register(c); err != nil {
				slog.Error("Cannot register counter", "metric_name", name, "err", err)
				return map[string]string{}
			}
			m.counters[name] = c
		}
		c.With(m.toLabels(metricTags)).Inc()
	} else {
		g, ok := m.gauges[name]
		if !ok {
			g = prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: name}, labelNames(metricTags))
			if err := m.registry.Register(g); err != nil {
				slog.Error("Cannot register gauge", "metric_name", name, "err", err)
				return map[string]string{}
			}
			m.gauges[name] = g
		}
		g.With(m.toLabels(metricTags)).Set(*value)
	}
	return metricTags
}

func (m *Metrics) toLabels(tags map[string]string) prometheus.Labels {
	l := make(prometheus.Labels, len(tags))
	for k, v := range tags {
		l[k] = v
	}
	return l
}

func labelNames(tags map[string]string) []string {
	names := make([]string, 0, len(tags))
	for k := range tags {
		names = append(names, k)
	}
	sort.Strings(names)
	return names
}

var (
	defaultMu sync.RWMutex
	Default   *Metrics
)

func SetDefault(m *Metrics) {
	defaultMu.Lock()
	defer defaultMu.Unlock()
	Default = m
}

func GetInstance() *Metrics {
	defaultMu.RLock()
	defer defaultMu.RUnlock()
	return Default
}

func (m *Metrics) PostFD(open, max float64) {
	if m == nil {
		return
	}
	if open >= 0 {
		v := open
		m.PostMetric("process_open_file_descriptors", &v, nil)
	}
	if max >= 0 {
		v := max
		m.PostMetric("process_max_file_descriptors", &v, nil)
	}
}

var ErrEmptyLabel = errors.New("empty label")
