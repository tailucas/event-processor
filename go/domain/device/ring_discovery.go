package device

import (
	"sync"
	"time"
)

// RingDiscovery tracks whether Ring device information has arrived over MQTT.
type RingDiscovery struct {
	mu                   sync.Mutex
	discoveryRequested   chan struct{}
	informationSeen      chan struct{}
	discoveryRequestedAt time.Time
	informationSeenAt    time.Time
	informationTopic     string
	liveInformationSeen  bool
	discoveryOnce        sync.Once
	informationOnce      sync.Once
}

func NewRingDiscovery() *RingDiscovery {
	return &RingDiscovery{
		discoveryRequested: make(chan struct{}),
		informationSeen:    make(chan struct{}),
	}
}

func (r *RingDiscovery) MarkDiscoveryRequested() {
	r.mu.Lock()
	defer r.mu.Unlock()
	select {
	case <-r.discoveryRequested:
		// already
	default:
		r.discoveryRequestedAt = time.Now()
		close(r.discoveryRequested)
	}
}

func (r *RingDiscovery) MarkRingInformation(topic string, retained bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !retained {
		r.liveInformationSeen = true
	}
	select {
	case <-r.informationSeen:
		// already
	default:
		r.informationSeenAt = time.Now()
		r.informationTopic = topic
		close(r.informationSeen)
	}
}

func (r *RingDiscovery) AwaitInformation(timeout time.Duration) bool {
	select {
	case <-r.informationSeen:
		return true
	case <-time.After(timeout):
		return false
	}
}

func (r *RingDiscovery) IsInformationSeen() bool {
	select {
	case <-r.informationSeen:
		return true
	default:
		return false
	}
}

func (r *RingDiscovery) IsRetainedInformationOnly() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.IsInformationSeen() && !r.liveInformationSeen
}

func (r *RingDiscovery) GetInformationTopic() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.informationTopic
}

var defaultRingDiscovery *RingDiscovery

func SetDefaultRingDiscovery(r *RingDiscovery) { defaultRingDiscovery = r }
func DefaultRingDiscovery() *RingDiscovery     { return defaultRingDiscovery }

func (r *RingDiscovery) GetDiscoveryRequestedAt() *time.Time {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.discoveryRequestedAt.IsZero() {
		return nil
	}
	t := r.discoveryRequestedAt
	return &t
}
