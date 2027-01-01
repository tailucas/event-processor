package device

import (
	"testing"
	"time"
)

func injectTriggerAt(th *TriggerHistory, key string, t time.Time) {
	th.mu.Lock()
	defer th.mu.Unlock()
	h := th.triggerHistory[key]
	h = append(h, t)
	th.triggerHistory[key] = h
	if _, ok := th.triggeredSince[key]; !ok {
		th.triggeredSince[key] = t
	}
}

func TestTriggerHistoryFull(t *testing.T) {
	h := NewTriggerHistory()
	if h.LastTriggered("k") != nil || h.SecondsSinceLastTriggered("k") != nil || h.GetTriggeredDuration("k") != nil {
		t.Fatal("unknown")
	}
	if h.IsTriggeredFor("k", 0) || h.TriggeredWithin("k", 60) || h.IsMultiTriggered("k", 1, 60) {
		t.Fatal("unknown false")
	}
	h.Triggered("k")
	if h.LastTriggered("k") == nil {
		t.Fatal("last")
	}
	sec := h.SecondsSinceLastTriggered("k")
	if sec == nil || *sec < 0 || *sec > 5 {
		t.Fatalf("seconds=%v", sec)
	}
	if h.GetTriggeredDuration("k") == nil || !h.IsTriggeredFor("k", 0) || !h.TriggeredWithin("k", 60) {
		t.Fatal("triggered")
	}
	h.UnTriggered("k")
	if h.GetTriggeredDuration("k") != nil || h.IsTriggeredFor("k", 0) {
		t.Fatal("untriggered")
	}
	if h.LastTriggered("k") == nil || !h.TriggeredWithin("k", 60) {
		t.Fatal("history remains")
	}

	// past event
	h2 := NewTriggerHistory()
	injectTriggerAt(h2, "k", time.Now().Add(-time.Hour))
	sec2 := h2.SecondsSinceLastTriggered("k")
	if sec2 == nil || *sec2 < 3595 || *sec2 > 3605 {
		t.Fatalf("past seconds=%v", sec2)
	}

	h3 := NewTriggerHistory()
	injectTriggerAt(h3, "k", time.Now().Add(-10*time.Second))
	if !h3.IsTriggeredFor("k", 5) || !h3.IsTriggeredFor("k", 10) || h3.IsTriggeredFor("k", 60) {
		t.Fatal("window")
	}
	if !h3.TriggeredWithin("k", 60) || h3.TriggeredWithin("k", 5) {
		t.Fatal("within")
	}

	now := time.Now()
	h4 := NewTriggerHistory()
	injectTriggerAt(h4, "k", now.Add(-30*time.Second))
	injectTriggerAt(h4, "k", now.Add(-20*time.Second))
	injectTriggerAt(h4, "k", now.Add(-10*time.Second))
	if !h4.IsMultiTriggered("k", 1, 15) {
		t.Fatal("multi1")
	}
	if h4.IsMultiTriggered("k", 2, 15) {
		t.Fatal("multi2")
	}
	if h4.IsMultiTriggered("k", 3, 15) {
		t.Fatal("multi3")
	}
	if !h4.IsMultiTriggered("k", 2, 25) || !h4.IsMultiTriggered("k", 3, 60) {
		t.Fatal("multi4")
	}

	h5 := NewTriggerHistory()
	h5.Triggered("k")
	if h5.IsMultiTriggered("k", 2, 60) {
		t.Fatal("insufficient")
	}

	// invalid args panic
	func() {
		defer func() {
			if r := recover(); r == nil {
				t.Fatal("expected panic")
			}
		}()
		h5.IsMultiTriggered("k", 0, 60)
	}()

	// trim
	h6 := NewTriggerHistory()
	for i := 0; i < 125; i++ {
		h6.Triggered("k")
	}
	h6.mu.Lock()
	if len(h6.triggerHistory["k"]) != 120 {
		t.Fatalf("len=%d", len(h6.triggerHistory["k"]))
	}
	h6.mu.Unlock()
	if h6.LastTriggered("k") == nil || !h6.IsMultiTriggered("k", 120, 60) {
		t.Fatal("trim recent")
	}
}
