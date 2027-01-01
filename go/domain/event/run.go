package event

import (
	"log/slog"
	"time"

	configadapter "github.com/tailucas/event-processor/adapter/config"
	dev "github.com/tailucas/event-processor/domain/device"
)

// Run processes the event. Simplified port of Java Event.run.
func (e *Event) Run(dc *configadapter.DeviceConfig) {
	now := time.Now().UnixMilli()
	_ = now
	if e.Device == nil {
		slog.Debug("Source posts no device details", "source", e.Source, "device_update", e.DeviceUpdate)
		return
	}
	deviceKey := e.Device.GetDeviceKey()
	if deviceKey == "" {
		slog.Error("No identifier for device", "source", e.Source, "device_type", e.Device.GetDeviceType())
		return
	}
	deviceLabel := e.Device.GetDeviceLabel()
	deviceType := e.Device.GetDeviceType()
	slog.Debug("Device identity", "device_type", deviceType, "device_key", deviceKey, "device_label", deviceLabel)

	// heartbeat handling (simplified)
	if e.Device.IsHeartbeat() || contains(e.Source, ".heartbeat.") {
		slog.Debug("Heartbeat", "source", e.Source)
		if dc != nil {
			_ = dc.PostDeviceInfo(e.Device)
		}
		// if not carries event, return
		if !carriesEvent(e.Device) {
			return
		}
	}

	if dc == nil {
		slog.Error("Cannot obtain device config provider")
		return
	}
	deviceConfig, err := dc.FetchInputDeviceConfig(deviceKey)
	if err != nil || deviceConfig == nil {
		slog.Warn("Device has no input configuration", "device_key", deviceKey, "source", e.Source)
		return
	}
	// wouldTriggerOutput not fully ported; assume true for now
	slog.Debug("Configuration", "device", deviceLabel, "config", deviceConfig)

	// linked outputs
	// (placeholder: no DB link fetch in simplified version)
	_ = deviceConfig
	_ = e.Conn
}

func contains(s, sub string) bool { return len(s) >= len(sub) && (func() bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub { return true }
	}
	return false
})() }

func carriesEvent(d *dev.Device) bool {
	// camera carries event if image present
	if d.GetType() == dev.TypeCamera {
		return len(d.Image) > 0
	}
	return true
}
