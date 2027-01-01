package device

import (
	"sort"
	"sync"
	"time"
)

// DeviceSnapshot is the newest value reported for each field of one Ring device.
type DeviceSnapshot struct {
	DeviceKey        string            `json:"device_key"`
	Component        string            `json:"component,omitempty"`
	LocationID       string            `json:"location_id,omitempty"`
	Label            string            `json:"label,omitempty"`
	Model            string            `json:"model,omitempty"`
	Availability     string            `json:"availability,omitempty"`
	BatteryLevel     *int              `json:"battery_level,omitempty"`
	BatteryLife      *int              `json:"battery_life,omitempty"`
	BatteryStatus    string            `json:"battery_status,omitempty"`
	WirelessSignal   *int              `json:"wireless_signal,omitempty"`
	WirelessNetwork  string            `json:"wireless_network,omitempty"`
	TamperStatus     string            `json:"tamper_status,omitempty"`
	CommStatus       string            `json:"comm_status,omitempty"`
	LinkQuality      string            `json:"link_quality,omitempty"`
	FirmwareStatus   string            `json:"firmware_status,omitempty"`
	DeviceReportedAt string            `json:"device_reported_at,omitempty"`
	LastSeen         string            `json:"last_seen,omitempty"`
	States           map[string]string `json:"states,omitempty"`
}

// DeviceState merges Ring device information across topics.
type DeviceState struct {
	mu      sync.RWMutex
	devices map[string]*DeviceSnapshot
}

// NewDeviceState creates an empty store.
func NewDeviceState() *DeviceState {
	return &DeviceState{devices: make(map[string]*DeviceSnapshot)}
}

// Record merges information from a Ring device into its snapshot.
// The Ring type is represented generically here; callers pass a map-like payload.
// For now we expose MergeSnapshot for direct use.
func (d *DeviceState) MergeSnapshot(snap DeviceSnapshot) {
	d.mu.Lock()
	defer d.mu.Unlock()
	prev, ok := d.devices[snap.DeviceKey]
	if !ok {
		cp := snap
		if cp.States == nil {
			cp.States = map[string]string{}
		}
		d.devices[snap.DeviceKey] = &cp
		return
	}
	merged := *prev
	if snap.Component != "" {
		merged.Component = snap.Component
	}
	if snap.LocationID != "" {
		merged.LocationID = snap.LocationID
	}
	if snap.Label != "" {
		merged.Label = snap.Label
	}
	if snap.Model != "" {
		merged.Model = snap.Model
	}
	if snap.Availability != "" {
		merged.Availability = snap.Availability
	}
	if snap.BatteryLevel != nil {
		merged.BatteryLevel = snap.BatteryLevel
	}
	if snap.BatteryLife != nil {
		merged.BatteryLife = snap.BatteryLife
	}
	if snap.BatteryStatus != "" {
		merged.BatteryStatus = snap.BatteryStatus
	}
	if snap.WirelessSignal != nil {
		merged.WirelessSignal = snap.WirelessSignal
	}
	if snap.WirelessNetwork != "" {
		merged.WirelessNetwork = snap.WirelessNetwork
	}
	if snap.TamperStatus != "" {
		merged.TamperStatus = snap.TamperStatus
	}
	if snap.CommStatus != "" {
		merged.CommStatus = snap.CommStatus
	}
	if snap.LinkQuality != "" {
		merged.LinkQuality = snap.LinkQuality
	}
	if snap.FirmwareStatus != "" {
		merged.FirmwareStatus = snap.FirmwareStatus
	}
	if snap.DeviceReportedAt != "" {
		merged.DeviceReportedAt = snap.DeviceReportedAt
	}
	if snap.LastSeen != "" {
		merged.LastSeen = snap.LastSeen
	}
	if merged.States == nil {
		merged.States = map[string]string{}
	}
	for k, v := range snap.States {
		merged.States[k] = v
	}
	d.devices[snap.DeviceKey] = &merged
}

// GetDevices returns all known devices sorted by label.
func (d *DeviceState) GetDevices() []DeviceSnapshot {
	d.mu.RLock()
	defer d.mu.RUnlock()
	out := make([]DeviceSnapshot, 0, len(d.devices))
	for _, v := range d.devices {
		cp := *v
		if cp.States != nil {
			m := make(map[string]string, len(cp.States))
			for k, val := range cp.States {
				m[k] = val
			}
			cp.States = m
		}
		out = append(out, cp)
	}
	sort.Slice(out, func(i, j int) bool {
		li, lj := out[i].Label, out[j].Label
		if li == "" {
			li = out[i].DeviceKey
		}
		if lj == "" {
			lj = out[j].DeviceKey
		}
		return li < lj
	})
	return out
}

// Size returns number of devices.
func (d *DeviceState) Size() int {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return len(d.devices)
}

// Reset clears all.
func (d *DeviceState) Reset() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.devices = make(map[string]*DeviceSnapshot)
}

// LastSeenNow sets LastSeen to now for a snapshot helper.
func NowISO() string { return time.Now().UTC().Format(time.RFC3339) }
