package metrics

import (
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

func (m *Metrics) PostMetric(name string, value *float64, tags map[string]string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	safeName := name
	if value == nil {
		c, ok := m.counters[safeName]
		if !ok {
			c = prometheus.NewCounterVec(prometheus.CounterOpts{Name: safeName}, labelNames(tags))
			m.registry.MustRegister(c)
			m.counters[safeName] = c
		}
		c.With(m.tags(tags)).Inc()
	} else {
		g, ok := m.gauges[safeName]
		if !ok {
			g = prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: safeName}, labelNames(tags))
			m.registry.MustRegister(g)
			m.gauges[safeName] = g
		}
		g.With(m.tags(tags)).Set(*value)
	}
}

func labelNames(tags map[string]string) []string {
	names := []string{"application", "device"}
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
		return "unknown"
	}
	var b strings.Builder
	for _, r := range v {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	out := b.String()
	if out == "" {
		return "unknown"
	}
	return out
}
