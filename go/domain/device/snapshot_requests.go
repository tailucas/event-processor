package device

import (
	"context"
	"strings"
	"sync"
	"time"
)

// SnapshotRequests remembers which trace asked a camera for a snapshot.
type pending struct {
	parent      context.Context
	requestedAt time.Time
}

var (
	snapshotMu      sync.Mutex
	snapshotPending = make(map[string]pending)
	snapshotTTL     = 2 * time.Minute
)

// Remember records that parent asked deviceKey for a snapshot.
func RememberSnapshot(deviceKey string, parent context.Context) {
	if strings.TrimSpace(deviceKey) == "" || parent == nil {
		return
	}
	snapshotMu.Lock()
	defer snapshotMu.Unlock()
	snapshotPending[deviceKey] = pending{parent: parent, requestedAt: time.Now()}
}

// Poll takes the request context recorded for one device.
func PollSnapshot(deviceKey string) context.Context {
	if strings.TrimSpace(deviceKey) == "" {
		return nil
	}
	snapshotMu.Lock()
	defer snapshotMu.Unlock()
	entry, ok := snapshotPending[deviceKey]
	if !ok {
		return nil
	}
	delete(snapshotPending, deviceKey)
	if time.Since(entry.requestedAt) > snapshotTTL {
		return nil
	}
	return entry.parent
}

// ClearSnapshotRequests clears all (tests).
func ClearSnapshotRequests() {
	snapshotMu.Lock()
	defer snapshotMu.Unlock()
	snapshotPending = make(map[string]pending)
}
