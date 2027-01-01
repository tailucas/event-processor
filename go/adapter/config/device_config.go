package configadapter

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	cfg "github.com/tailucas/event-processor/domain/config"
)

type DeviceConfig struct {
	HTTPClient   *http.Client
	Host         string
	Port         string
	haConfigCache map[string]cfg.HAConfig
}

func New(host, port string) *DeviceConfig {
	return &DeviceConfig{
		HTTPClient:    &http.Client{Timeout: 2 * time.Second},
		Host:          host,
		Port:          port,
		haConfigCache: make(map[string]cfg.HAConfig),
	}
}

func (d *DeviceConfig) url(path, deviceKey string) string {
	u := &url.URL{Scheme: "http", Host: d.Host + ":" + d.Port, Path: path}
	q := u.Query()
	q.Set("device_key", deviceKey)
	u.RawQuery = q.Encode()
	return u.String()
}

func (d *DeviceConfig) FetchInputDeviceConfig(deviceKey string) (*cfg.InputConfig, error) {
	var out []cfg.InputConfig
	if err := d.get("/api/input_config", deviceKey, &out); err != nil {
		return nil, err
	}
	if len(out) != 1 {
		return nil, fmt.Errorf("expected exactly 1 configuration item for %s", deviceKey)
	}
	if out[0].DeviceKey != deviceKey {
		return nil, fmt.Errorf("device key mismatch")
	}
	return &out[0], nil
}

func (d *DeviceConfig) FetchOutputDeviceConfig(deviceKey string) (*cfg.OutputConfig, error) {
	var out []cfg.OutputConfig
	if err := d.get("/api/output_config", deviceKey, &out); err != nil {
		return nil, err
	}
	if len(out) != 1 {
		return nil, fmt.Errorf("expected exactly 1 configuration item for %s", deviceKey)
	}
	if out[0].DeviceKey != deviceKey {
		return nil, fmt.Errorf("device key mismatch")
	}
	return &out[0], nil
}

func (d *DeviceConfig) PutHaConfig(ha cfg.HAConfig) {
	for _, id := range ha.Device.IDs {
		d.haConfigCache[id] = ha
	}
}
func (d *DeviceConfig) GetHaConfig(deviceID string) *cfg.HAConfig {
	if v, ok := d.haConfigCache[deviceID]; ok {
		cp := v
		return &cp
	}
	return nil
}

func (d *DeviceConfig) get(path, deviceKey string, v interface{}) error {
	resp, err := d.HTTPClient.Get(d.url(path, deviceKey))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("http %d: %s", resp.StatusCode, string(body))
	}
	return json.Unmarshal(body, v)
}

func (d *DeviceConfig) PostDeviceInfo(device interface{}) error {
	b, err := json.Marshal(device)
	if err != nil {
		return err
	}
	resp, err := d.HTTPClient.Post("http://"+d.Host+":"+d.Port+"/api/device_info", "application/json", bytes.NewReader(b))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return nil
}

func (d *DeviceConfig) FetchLinkedOutputs(deviceKey string) ([]cfg.OutputConfig, error) {
	var out []cfg.OutputConfig
	if err := d.get("/api/output_link", deviceKey, &out); err != nil {
		return nil, err
	}
	return out, nil
}
