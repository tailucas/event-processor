package device

import (
	"time"

	"github.com/tailucas/event-processor/domain/config"
)

// Generic is the common interface for devices processed by Event.
type Generic interface {
	GetDeviceKey() string
	GetDeviceLabel() string
	GetDeviceType() string
	GetMessageType() string
	GetGroupName() string
	GetLocation() string
	GetTriggerStateDescription() string
	IsHeartbeat() bool
	WouldTriggerOutput(*config.InputConfig) bool
	GetType() Type
	IsActive() bool
	CarriesEvent() bool
	GetConfig() interface{}
	LastTriggered() time.Time
	TriggerGroup() []*Device
	IsInput() bool
	IsOutput() bool
}
