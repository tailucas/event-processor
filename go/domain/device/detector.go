package device

import (
	"strings"

	"github.com/tailucas/event-processor/domain/config"
)

type Detector struct {
	Device
}

func (d *Detector) GetDeviceType() string { return "detector" }
func (d *Detector) GetType() Type         { return TypeDetector }
func (d *Detector) IsInput() bool         { return true }
func (d *Detector) IsOutput() bool        { return false }
func (d *Detector) WouldTriggerOutput(ic *config.InputConfig) bool {
	st := strings.ToLower(d.State)
	if st == "active" || st == "on" || st == "triggered" {
		d.TriggerStateDescription = d.GetDeviceLabel() + " is in an active state " + d.State
		return true
	}
	return false
}
func (d *Detector) String() string {
	return "Detector [" + d.GetDeviceLabel() + "]"
}
