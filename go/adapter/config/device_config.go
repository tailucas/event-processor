package configadapter

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/tailucas/event-processor/adapter/telemetry"
	cfg "github.com/tailucas/event-processor/domain/config"
)

var ErrNotFound = errors.New("configuration not found")

type cacheEntry struct {
	at   time.Time
	body []byte
}

type DeviceConfig struct {
	HTTPClient    *http.Client
	Host          string
	Port          string
	mu            sync.Mutex
	haConfigCache map[string]cfg.HAConfig
	configCache   map[string]cacheEntry
	// cacheDeps maps a device key to cache entries that indirectly depend on it
	// (for example an input's /api/output_link entry naming that output).
	cacheDeps map[string]map[string]struct{}
}

func New(host, port string) *DeviceConfig {
	return &DeviceConfig{
		HTTPClient:    &http.Client{Timeout: 2 * time.Second},
		Host:          host,
		Port:          port,
		haConfigCache: make(map[string]cfg.HAConfig),
		configCache:   make(map[string]cacheEntry),
		cacheDeps:     make(map[string]map[string]struct{}),
	}
}

func (d *DeviceConfig) url(path, deviceKey string) string {
	u := &url.URL{Scheme: "http", Host: d.Host + ":" + d.Port, Path: path}
	q := u.Query()
	q.Set("device_key", deviceKey)
	u.RawQuery = q.Encode()
	return u.String()
}

func cacheKey(deviceKey, path string) string {
	return deviceKey + "\x00" + path
}

func (d *DeviceConfig) FetchInputDeviceConfig(deviceKey string) (*cfg.InputConfig, error) {
	var out []cfg.InputConfig
	if err := d.get("/api/input_config", deviceKey, &out); err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, nil
		}
		return nil, err
	}
	if len(out) == 0 {
		return nil, nil
	}
	if len(out) != 1 {
		return nil, fmt.Errorf("expected exactly 1 configuration item for %s", deviceKey)
	}
	if out[0].DeviceKey != deviceKey {
		return nil, fmt.Errorf("device key mismatch: expected %s, got %s", deviceKey, out[0].DeviceKey)
	}
	return &out[0], nil
}

func (d *DeviceConfig) FetchOutputDeviceConfig(deviceKey string) (*cfg.OutputConfig, error) {
	var out []cfg.OutputConfig
	if err := d.get("/api/output_config", deviceKey, &out); err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, nil
		}
		return nil, err
	}
	if len(out) == 0 {
		return nil, nil
	}
	if len(out) != 1 {
		return nil, fmt.Errorf("expected exactly 1 configuration item for %s", deviceKey)
	}
	if out[0].DeviceKey != deviceKey {
		return nil, fmt.Errorf("device key mismatch: expected %s, got %s", deviceKey, out[0].DeviceKey)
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
	removed := make(map[string]struct{})
	prefix := deviceKey + "\x00"
	for k := range d.configCache {
		if strings.HasPrefix(k, prefix) {
			removed[k] = struct{}{}
		}
	}
	for k := range d.cacheDeps[deviceKey] {
		removed[k] = struct{}{}
	}
	delete(d.cacheDeps, deviceKey)
	for k := range removed {
		delete(d.configCache, k)
	}
	for dep, keys := range d.cacheDeps {
		for k := range removed {
			delete(keys, k)
		}
		if len(keys) == 0 {
			delete(d.cacheDeps, dep)
		}
	}
}

func (d *DeviceConfig) addCacheDependency(deviceKey, key string) {
	if deviceKey == "" {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.cacheDeps == nil {
		d.cacheDeps = make(map[string]map[string]struct{})
	}
	if d.cacheDeps[deviceKey] == nil {
		d.cacheDeps[deviceKey] = make(map[string]struct{})
	}
	d.cacheDeps[deviceKey][key] = struct{}{}
}

func (d *DeviceConfig) get(path, deviceKey string, v interface{}) error {
	body, status, err := d.cachedGet(path, deviceKey)
	if err != nil {
		return err
	}
	if status == http.StatusNotFound {
		return ErrNotFound
	}
	if status/100 != 2 {
		detail := strings.TrimSpace(string(body))
		if len(detail) > 200 {
			detail = detail[:200]
		}
		return fmt.Errorf("config server %s for %s returned HTTP %d: %s", path, deviceKey, status, detail)
	}
	if len(body) == 0 {
		return fmt.Errorf("config server %s for %s returned an empty response body", path, deviceKey)
	}
	if err := json.Unmarshal(body, v); err != nil {
		return fmt.Errorf("cannot decode %s for %s: %w", path, deviceKey, err)
	}
	return nil
}

func (d *DeviceConfig) cachedGet(path, deviceKey string) ([]byte, int, error) {
	key := cacheKey(deviceKey, path)
	d.mu.Lock()
	if d.configCache == nil {
		d.configCache = make(map[string]cacheEntry)
	}
	if e, ok := d.configCache[key]; ok && time.Since(e.at) <= time.Hour {
		body := append([]byte(nil), e.body...)
		d.mu.Unlock()
		return body, http.StatusOK, nil
	}
	d.mu.Unlock()

	resp, err := d.HTTPClient.Get(d.url(path, deviceKey))
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	body, readErr := io.ReadAll(resp.Body)
	if readErr != nil {
		return nil, 0, readErr
	}
	if resp.StatusCode/100 == 2 || resp.StatusCode == http.StatusNotFound {
		d.mu.Lock()
		if d.configCache == nil {
			d.configCache = make(map[string]cacheEntry)
		}
		d.configCache[key] = cacheEntry{at: time.Now(), body: append([]byte(nil), body...)}
		d.mu.Unlock()
	}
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
			if attempt < 2 {
				time.Sleep(250 * time.Millisecond)
			}
			continue
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode/100 != 2 {
			telemetry.RecordDeviceConfigPostFailure(context.Background(), "http_status")
			return fmt.Errorf("config server device_info returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
		}
		return nil
	}
	if lastErr != nil {
		telemetry.RecordDeviceConfigPostFailure(context.Background(), "io")
	}
	return lastErr
}

func (d *DeviceConfig) FetchLinkedOutputs(deviceKey string) ([]cfg.OutputConfig, error) {
	var out []cfg.OutputConfig
	if err := d.get("/api/output_link", deviceKey, &out); err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, nil
		}
		return nil, err
	}
	if len(out) == 0 {
		return nil, nil
	}
	key := cacheKey(deviceKey, "/api/output_link")
	for _, output := range out {
		d.addCacheDependency(output.DeviceKey, key)
	}
	return out, nil
}

func (d *DeviceConfig) FetchMeterConfig(deviceKey string) (*cfg.MeterConfig, error) {
	var out []cfg.MeterConfig
	if err := d.get("/api/meter_config", deviceKey, &out); err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, nil
		}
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

func (d *DeviceConfig) Close() {
	if d.HTTPClient != nil {
		d.HTTPClient.CloseIdleConnections()
	}
}
