package configadapter

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sync"
	"time"

	cfg "github.com/tailucas/event-processor/domain/config"
)

type DeviceConfig struct {
	HTTPClient    *http.Client
	Host          string
	Port          string
	mu            sync.Mutex
	haConfigCache map[string]cfg.HAConfig
	configCache   map[string]cacheEntry
}
type cacheEntry struct {
	at   time.Time
	data interface{}
}

func New(host, port string) *DeviceConfig {
	return &DeviceConfig{
		HTTPClient:    &http.Client{Timeout: 2 * time.Second},
		Host:          host,
		Port:          port,
		haConfigCache: make(map[string]cfg.HAConfig),
		configCache:   make(map[string]cacheEntry),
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
	if len(out) == 0 {
		return nil, nil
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
	if len(out) == 0 {
		return nil, nil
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
	if ha.Device == nil {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.haConfigCache == nil {
		d.haConfigCache = make(map[string]cfg.HAConfig)
	}
	for _, id := range ha.Device.IDs {
		d.haConfigCache[id] = ha
	}
}
func (d *DeviceConfig) GetHaConfig(deviceID string) *cfg.HAConfig {
	d.mu.Lock()
	defer d.mu.Unlock()
	if v, ok := d.haConfigCache[deviceID]; ok {
		cp := v
		return &cp
	}
	return nil
}

func (d *DeviceConfig) InvalidateConfiguration(deviceKey string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.configCache == nil {
		return
	}
	keysToRemove := make([]string, 0)
	for k, v := range d.configCache {
		if len(k) >= len(deviceKey) && k[:len(deviceKey)] == deviceKey {
			keysToRemove = append(keysToRemove, k)
			continue
		}
		if b, ok := v.data.([]byte); ok && containsBytes(b, []byte(deviceKey)) {
			keysToRemove = append(keysToRemove, k)
		}
	}
	for _, k := range keysToRemove {
		delete(d.configCache, k)
	}
}

func (d *DeviceConfig) get(path, deviceKey string, v interface{}) error {
	body, status, err := d.cachedGet(path, deviceKey)
	if err != nil {
		return err
	}
	if status/100 != 2 {
		return nil
	}
	if len(body) == 0 {
		return fmt.Errorf("empty response body")
	}
	return json.Unmarshal(body, v)
}

func (d *DeviceConfig) cachedGet(path, deviceKey string) ([]byte, int, error) {
	cacheKey := deviceKey + "/" + path
	d.mu.Lock()
	if d.configCache == nil {
		d.configCache = make(map[string]cacheEntry)
	}
	if e, ok := d.configCache[cacheKey]; ok && time.Since(e.at) <= time.Hour {
		if b, ok := e.data.([]byte); ok {
			d.mu.Unlock()
			return b, 200, nil
		}
	}
	d.mu.Unlock()
	resp, err := d.HTTPClient.Get(d.url(path, deviceKey))
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode/100 != 2 {
		return body, resp.StatusCode, nil
	}
	d.mu.Lock()
	d.configCache[cacheKey] = cacheEntry{at: time.Now(), data: body}
	d.mu.Unlock()
	return body, resp.StatusCode, nil
}

func (d *DeviceConfig) PostDeviceInfo(device interface{}) error {
	b, err := json.Marshal(device)
	if err != nil {
		return err
	}
	var lastErr error
	for attempt := 1; attempt <= 2; attempt++ {
		resp, err := d.HTTPClient.Post("http://"+d.Host+":"+d.Port+"/api/device_info", "application/json", bytes.NewReader(b))
		if err != nil {
			lastErr = err
			time.Sleep(250 * time.Millisecond)
			continue
		}
		resp.Body.Close()
		return nil
	}
	return lastErr
}

func (d *DeviceConfig) FetchLinkedOutputs(deviceKey string) ([]cfg.OutputConfig, error) {
	var out []cfg.OutputConfig
	if err := d.get("/api/output_link", deviceKey, &out); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

func (d *DeviceConfig) FetchMeterConfig(deviceKey string) (*cfg.MeterConfig, error) {
	var out []cfg.MeterConfig
	if err := d.get("/api/meter_config", deviceKey, &out); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, nil
	}
	if len(out) != 1 {
		return nil, fmt.Errorf("expected exactly 1 configuration item for %s", deviceKey)
	}
	return &out[0], nil
}

func (d *DeviceConfig) Close() {}

func containsBytes(haystack, needle []byte) bool {
	if len(needle) == 0 {
		return true
	}
	for i := 0; i+len(needle) <= len(haystack); i++ {
		match := true
		for j := range needle {
			if haystack[i+j] != needle[j] {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}
