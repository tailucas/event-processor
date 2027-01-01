package metrics

import (
	"fmt"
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
		registry:   reg,
	}
}

func (m *Metrics) Registry() *prometheus.Registry { return m.registry }

func (m *Metrics) tags(tags map[string]string) prometheus.Labels {
	l := prometheus.Labels{"application": sanitizeLabel(m.appName), "device": sanitizeLabel(m.deviceName)}
	for k, v := range tags {
		l[sanitizeLabel(k)] = sanitizeLabel(v)
	}
	return l
}

func (m *Metrics) PostMetric(name string, value *float64, tags map[string]string) (result map[string]string) {
	if name == "" {
		panic("no metric name specified")
	}
	defer func() {
		if r := recover(); r != nil {
			result = map[string]string{}
		}
	}()
	m.mu.Lock()
	defer m.mu.Unlock()
	safeName := name
	metricTags, err := m.getNormalizedMetricTags(tags)
	if err != nil {
		return map[string]string{}
	}
	if value == nil {
		c, ok := m.counters[safeName]
		if !ok {
			c = prometheus.NewCounterVec(prometheus.CounterOpts{Name: safeName}, labelNames(metricTags))
			m.registry.MustRegister(c)
			m.counters[safeName] = c
		}
		c.With(m.toLabels(metricTags)).Inc()
	} else {
		g, ok := m.gauges[safeName]
		if !ok {
			g = prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: safeName}, labelNames(metricTags))
			m.registry.MustRegister(g)
			m.gauges[safeName] = g
		}
		g.With(m.toLabels(metricTags)).Set(*value)
	}
	return metricTags
}

func (m *Metrics) getNormalizedMetricTags(tags map[string]string) (map[string]string, error) {
	metricTags := map[string]string{"application": sanitizeLabel(m.appName), "device": sanitizeLabel(m.deviceName)}
	if tags != nil {
		for k, v := range tags {
			metricTags[k] = sanitizeLabel(v)
		}
	}
	// validate non-empty
	for _, v := range metricTags {
		if v == "" {
			return nil, fmt.Errorf("empty label")
		}
	}
	return metricTags, nil
}

func (m *Metrics) toLabels(tags map[string]string) prometheus.Labels {
	l := prometheus.Labels{}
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
	return names
}

var Default *Metrics

func SetDefault(m *Metrics) { Default = m }
func GetInstance() *Metrics { return Default }

func (m *Metrics) PostFD(open, max float64) {
	if open >= 0 {
		v := open
		m.PostMetric("process_open_file_descriptors", &v, nil)
	}
	if max >= 0 {
		v := max
		m.PostMetric("process_max_file_descriptors", &v, nil)
	}
}

func sanitizeLabel(v string) string {
	if v == "" {
		panic("empty label")
	}
	return v
}
