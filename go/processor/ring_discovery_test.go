package processor

import (
	"context"
	"sync"
	"testing"

	dev "github.com/tailucas/event-processor/domain/device"
)

type mockPD struct {
	mu        sync.Mutex
	triggers  int
	resolves  int
	lastDedup string
}

func (m *mockPD) Trigger(ctx context.Context, dedupKey, summary, source, severity string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.triggers++
	m.lastDedup = dedupKey
	return "ok", nil
}
func (m *mockPD) Resolve(ctx context.Context, dedupKey string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.resolves++
	m.lastDedup = dedupKey
	return "ok", nil
}

func TestRaiseRingDiscoveryIncidentOnce(t *testing.T) {
	ResetRingDiscoveryIncidentState()
	pd := &mockPD{}
	SetPagerDuty(pd, "test-routing-key", "test_app", "test_device", func(string) bool { return true })
	RaiseRingDiscoveryIncident(120)
	RaiseRingDiscoveryIncident(120)
	if pd.triggers != 1 {
		t.Fatalf("triggers=%d", pd.triggers)
	}
	if pd.lastDedup != "test_app-ring-discovery" {
		t.Fatalf("dedup=%s", pd.lastDedup)
	}
}

func TestResolveRingDiscoveryIncidentOnce(t *testing.T) {
	ResetRingDiscoveryIncidentState()
	pd := &mockPD{}
	SetPagerDuty(pd, "test-routing-key", "test_app", "test_device", func(string) bool { return true })
	RaiseRingDiscoveryIncident(120)
	ResolveRingDiscoveryIncident()
	ResolveRingDiscoveryIncident()
	if pd.resolves != 1 {
		t.Fatalf("resolves=%d", pd.resolves)
	}
}

func TestRaiseSkippedWhenFlagDisabled(t *testing.T) {
	ResetRingDiscoveryIncidentState()
	pd := &mockPD{}
	SetPagerDuty(pd, "test-routing-key", "test_app", "test_device", func(string) bool { return false })
	RaiseRingDiscoveryIncident(120)
	if pd.triggers != 0 {
		t.Fatalf("triggers=%d", pd.triggers)
	}
}

func TestAwaitRingDeviceInformation(t *testing.T) {
	rd := dev.NewRingDiscovery()
	rd.MarkDiscoveryRequested()
	rd.MarkRingInformation("ring/location/alarm/device-123/status", false)
	if !AwaitRingDeviceInformation(rd, 1) {
		t.Fatal("expected true")
	}
	if !AwaitRingDeviceInformation(dev.NewRingDiscovery(), 0) {
		t.Fatal("disabled should pass")
	}
}
