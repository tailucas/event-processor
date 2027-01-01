package event

import (
	pd "github.com/tailucas/event-processor/adapter/alerting/pagerduty"
	configadapter "github.com/tailucas/event-processor/adapter/config"
)

var (
	DeviceConfigGlobal *configadapter.DeviceConfig
	PagerDutyGlobal    *pd.Client
	PagerDutyKeyGlobal string
	AppNameGlobal      string
	DeviceNameGlobal   string
	IsFeatureEnabled   func(string) bool
)

func SetDeviceConfig(dc *configadapter.DeviceConfig) { DeviceConfigGlobal = dc }
func ConfigurePagerDuty(client *pd.Client, key, appName, deviceName string, fn func(string) bool) {
	PagerDutyGlobal = client
	PagerDutyKeyGlobal = key
	AppNameGlobal = appName
	DeviceNameGlobal = deviceName
	IsFeatureEnabled = fn
}
