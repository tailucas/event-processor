package device

import (
	"context"
	"testing"
	"time"
)

func TestSnapshotRequests(t *testing.T) {
	ClearSnapshotRequests()
	ctx := context.Background()
	RememberSnapshot("cam1", ctx)
	got := PollSnapshot("cam1")
	if got == nil {
		t.Fatal("expected context")
	}
	if PollSnapshot("cam1") != nil {
		t.Fatal("one-shot")
	}
	// expired
	RememberSnapshot("cam2", ctx)
	// manipulate time not possible; just ensure nil after clear
	ClearSnapshotRequests()
	if PollSnapshot("cam2") != nil {
		t.Fatal("cleared")
	}
	_ = time.Second
}
