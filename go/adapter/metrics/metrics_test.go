package metrics

import (
	"testing"
)

func TestMetricsParity(t *testing.T) {
	m := New("Test App", "Test Device")
	tags := m.PostMetric("counter_posts", nil, map[string]string{"input_label": "Kitchen Smoke"})
	if len(tags) != 3 || tags["application"] != "Test App" || tags["device"] != "Test Device" || tags["input_label"] != "Kitchen Smoke" {
		t.Fatalf("tags=%v", tags)
	}
	tags2 := m.PostMetric("counter_no_tags", nil, nil)
	if len(tags2) != 2 {
		t.Fatalf("tags2=%v", tags2)
	}
	tags3 := m.PostMetric("gauge_value", ptr(42.5), nil)
	if len(tags3) != 2 {
		t.Fatalf("tags3=%v", tags3)
	}
	tags4 := m.PostMetric("gauge_tagged", ptr(1.0), map[string]string{"queue": "events"})
	if len(tags4) != 3 || tags4["queue"] != "events" {
		t.Fatalf("tags4=%v", tags4)
	}
	// repeated
	m.PostMetric("counter_reused", nil, nil)
	tags5 := m.PostMetric("counter_reused", nil, nil)
	if tags5["application"] != "Test App" {
		t.Fatalf("tags5=%v", tags5)
	}
	// pass-through
	tags6 := m.PostMetric("pass_through_metric", nil, map[string]string{"weird/tag": "a.b"})
	if tags6["weird/tag"] != "a.b" {
		t.Fatalf("tags6=%v", tags6)
	}
	// invalid empty value contained
	func() {
		defer func() { recover() }()
		tags7 := m.PostMetric("invalid_tag_value", nil, map[string]string{"empty": ""})
		if len(tags7) != 0 {
			t.Fatalf("tags7=%v", tags7)
		}
	}()
	// normalized null
	nt, _ := m.getNormalizedMetricTags(nil)
	if len(nt) != 2 {
		t.Fatalf("nt=%v", nt)
	}
	// null metric name rejected
	func() {
		defer func() {
			if r := recover(); r == nil {
				t.Fatal("expected panic")
			}
		}()
		m.PostMetric("", nil, nil)
	}()
	// singleton
	SetDefault(m)
	if GetInstance() != m {
		t.Fatal("singleton")
	}
}

func ptr(v float64) *float64 { return &v }
