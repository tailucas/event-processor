package device

import (
	"sync"
	"time"
)

const maxTriggerHistory = 120

type TriggerHistory struct {
	mu             sync.Mutex
	triggeredSince map[string]time.Time
	triggerHistory map[string][]time.Time
}

func NewTriggerHistory() *TriggerHistory {
	return &TriggerHistory{
		triggeredSince: make(map[string]time.Time),
		triggerHistory: make(map[string][]time.Time),
	}
}

func (t *TriggerHistory) LastTriggered(deviceKey string) *time.Time {
	t.mu.Lock()
	defer t.mu.Unlock()
	h := t.triggerHistory[deviceKey]
	if len(h) == 0 {
		return nil
	}
	v := h[len(h)-1]
	return &v
}

func (t *TriggerHistory) SecondsSinceLastTriggered(deviceKey string) *int64 {
	last := t.LastTriggered(deviceKey)
	if last == nil {
		return nil
	}
	v := int64(time.Since(*last).Seconds())
	return &v
}

func (t *TriggerHistory) Triggered(deviceKey string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	h := t.triggerHistory[deviceKey]
	if len(h) >= maxTriggerHistory {
		// remove oldest
		h = h[1:]
	}
	now := time.Now()
	if len(h) > 0 {
		prev := h[len(h)-1]
		if now.Sub(prev).Seconds() > 600 {
			t.triggeredSince[deviceKey] = now
		} else {
			if _, ok := t.triggeredSince[deviceKey]; !ok {
				t.triggeredSince[deviceKey] = now
			}
		}
	} else {
		t.triggeredSince[deviceKey] = now
	}
	h = append(h, now)
	t.triggerHistory[deviceKey] = h
}

func (t *TriggerHistory) UnTriggered(deviceKey string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.triggeredSince, deviceKey)
}

func (t *TriggerHistory) GetTriggeredDuration(deviceKey string) *int64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	moment, ok := t.triggeredSince[deviceKey]
	if !ok {
		return nil
	}
	v := int64(time.Since(moment).Seconds())
	return &v
}

func (t *TriggerHistory) IsTriggeredFor(deviceKey string, seconds int) bool {
	d := t.GetTriggeredDuration(deviceKey)
	if d == nil {
		return false
	}
	return *d >= int64(seconds)
}

func (t *TriggerHistory) IsMultiTriggered(deviceKey string, times, seconds int) bool {
	if times <= 0 || seconds <= 0 || times > maxTriggerHistory {
		panic("invalid inputs")
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	h, ok := t.triggerHistory[deviceKey]
	if !ok || len(h) == 0 {
		return false
	}
	desiredIndex := (len(h) - 1) - (times - 1)
	if desiredIndex < 0 {
		return false
	}
	moment := h[desiredIndex]
	interval := int64(time.Since(moment).Seconds())
	return interval < int64(seconds)
}

func (t *TriggerHistory) TriggeredWithin(deviceKey string, seconds int) bool {
	return t.IsMultiTriggered(deviceKey, 1, seconds)
}
