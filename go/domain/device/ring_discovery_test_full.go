package device

import (
	"testing"
	"time"
)

func TestRingDiscoveryFull(t *testing.T) {
	rd := NewRingDiscovery()
	if rd.IsInformationSeen() {
		t.Fatal("seen")
	}
	start := time.Now()
	if rd.AwaitInformation(20 * time.Millisecond) {
		t.Fatal("should timeout")
	}
	if time.Since(start) < 20*time.Millisecond {
		t.Fatal("too fast")
	}
	if rd.GetInformationTopic() != "" {
		t.Fatal("topic")
	}

	rd2 := NewRingDiscovery()
	rd2.MarkDiscoveryRequested()
	rd2.MarkRingInformation("status", false)
	if !rd2.IsInformationSeen() || !rd2.AwaitInformation(20*time.Millisecond) || rd2.GetInformationTopic() != "status" {
		t.Fatal("seen before wait")
	}
	if rd2.GetDiscoveryRequestedAt() == nil {
		t.Fatal("requested at")
	}

	rd3 := NewRingDiscovery()
	rd3.MarkDiscoveryRequested()
	done := make(chan struct{})
	go func() {
		time.Sleep(20 * time.Millisecond)
		rd3.MarkRingInformation("status", false)
		close(done)
	}()
	if !rd3.AwaitInformation(time.Second) {
		t.Fatal("wake")
	}
	<-done

	rd4 := NewRingDiscovery()
	rd4.MarkRingInformation("status", false)
	rd4.MarkRingInformation("motion", false)
	if rd4.GetInformationTopic() != "status" {
		t.Fatal("first topic")
	}

	rd5 := NewRingDiscovery()
	rd5.MarkRingInformation("status", true)
	if !rd5.IsInformationSeen() || !rd5.IsRetainedInformationOnly() {
		t.Fatal("retained")
	}
	rd5.MarkRingInformation("motion", false)
	if rd5.IsRetainedInformationOnly() {
		t.Fatal("live clears")
	}

	rd6 := NewRingDiscovery()
	if rd6.GetDiscoveryRequestedAt() != nil {
		t.Fatal("not requested")
	}
	rd6.MarkDiscoveryRequested()
	first := rd6.GetDiscoveryRequestedAt()
	rd6.MarkDiscoveryRequested()
	if rd6.GetDiscoveryRequestedAt() != first {
		t.Fatal("recorded once")
	}
}
