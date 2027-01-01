package device

import (
	"testing"
	"time"
)

func TestRingDiscovery(t *testing.T) {
	r := NewRingDiscovery()
	if r.IsInformationSeen() {
		t.Fatal("should not seen")
	}
	r.MarkDiscoveryRequested()
	r.MarkRingInformation("topic", true)
	if !r.IsInformationSeen() {
		t.Fatal("should seen")
	}
	if !r.IsRetainedInformationOnly() {
		t.Fatal("retained only")
	}
	if !r.AwaitInformation(time.Millisecond) {
		t.Fatal("await")
	}
}
