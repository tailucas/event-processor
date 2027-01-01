package device

func NewCamera(d *Device) *Camera {
	c := &Camera{}
	c.Device = *d
	return c
}

func NewDetector(d *Device) *Detector {
	det := &Detector{}
	det.Device = *d
	return det
}
