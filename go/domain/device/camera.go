package device

import (
	"fmt"

	"github.com/tailucas/event-processor/domain/config"
)

type Camera struct {
	Device
}

func (c *Camera) GetDeviceType() string { return "camera" }
func (c *Camera) GetType() Type         { return TypeCamera }
func (c *Camera) IsInput() bool         { return true }
func (c *Camera) IsOutput() bool        { return true }
func (c *Camera) CarriesEvent() bool    { return len(c.Image) > 0 }
func (c *Camera) WouldTriggerOutput(ic *config.InputConfig) bool {
	if len(c.Image) == 0 {
		c.TriggerStateDescription = "unspecified"
		return false
	}
	c.TriggerStateDescription = fmt.Sprintf("%d bytes of image data present", len(c.Image))
	return true
}
func (c *Camera) String() string {
	return "Camera [" + c.GetDeviceLabel() + "]"
}
