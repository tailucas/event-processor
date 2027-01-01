package device

import (
	"context"
	"testing"
)

func TestSnapshotRequestsJava(t *testing.T) {
	ClearSnapshotRequests()
	ctx := context.Background()
	RememberSnapshot("cam-1", ctx)
	if linked := PollSnapshot("cam-1"); linked == nil {
		t.Fatal("first")
	}
	if PollSnapshot("cam-1") != nil {
		t.Fatal("one-shot")
	}
	RememberSnapshot("cam-1", ctx)
	_ = PollSnapshot("cam-1")
	RememberSnapshot("cam-2", ctx)
	if PollSnapshot("cam-1") != nil {
		t.Fatal("other device")
	}
	RememberSnapshot("", ctx)
	RememberSnapshot("  ", ctx)
	if PollSnapshot("") != nil || PollSnapshot("  ") != nil {
		t.Fatal("blank")
	}
}
