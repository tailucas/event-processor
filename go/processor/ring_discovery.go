package processor

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/tailucas/event-processor/adapter/metrics"
	dev "github.com/tailucas/event-processor/domain/device"
)

type PagerDutyClient interface {
	Trigger(ctx context.Context, dedupKey, summary, source, severity string) (string, error)
	Resolve(ctx context.Context, dedupKey string) (string, error)
}

var (
	AppName                 string
	DeviceName              string
	PagerDuty               PagerDutyClient
	PagerDutyRoutingKey     string
	IsFeatureEnabled        func(string) bool
	ringDiscoveryIncidentMu sync.Mutex
	ringDiscoveryRaised     bool
)

func SetPagerDuty(client PagerDutyClient, routingKey, appName, deviceName string, featureFn func(string) bool) {
	PagerDuty = client
	PagerDutyRoutingKey = routingKey
	AppName = appName
	DeviceName = deviceName
	IsFeatureEnabled = featureFn
}

func RingDiscoveryDedupKey() string {
	return AppName + "-ring-discovery"
}

func AwaitRingDeviceInformation(rd *dev.RingDiscovery, timeoutSeconds int) bool {
	return AwaitRingDeviceInformationContext(context.Background(), rd, timeoutSeconds)
}

func AwaitRingDeviceInformationContext(ctx context.Context, rd *dev.RingDiscovery, timeoutSeconds int) bool {
	if timeoutSeconds <= 0 {
		slog.Warn("Not awaiting Ring device information, disabled by configuration", "setting", "RING_DISCOVERY_TIMEOUT_SECONDS")
		return true
	}
	seen := rd.AwaitInformationContext(ctx, time.Duration(timeoutSeconds)*time.Second)
	if seen {
		slog.Info("Ring device information is available", "topic", rd.GetInformationTopic())
		if m := metrics.GetInstance(); m != nil {
			m.PostMetric("ring_discovery", nil, map[string]string{"result": "received"})
		}
		return true
	}
	slog.Error("No Ring device information after MQTT discovery", "timeout_seconds", timeoutSeconds)
	if m := metrics.GetInstance(); m != nil {
		m.PostMetric("ring_discovery", nil, map[string]string{"result": "missing"})
	}
	RaiseRingDiscoveryIncident(timeoutSeconds)
	return false
}

func RaiseRingDiscoveryIncident(timeoutSeconds int) {
	if IsFeatureEnabled == nil || !IsFeatureEnabled("pager-duty-tickets") {
		slog.Warn("Not raising PagerDuty event for missing Ring device information, disabled with feature flag", "feature_flag", "pager-duty-tickets")
		return
	}
	ringDiscoveryIncidentMu.Lock()
	if ringDiscoveryRaised {
		ringDiscoveryIncidentMu.Unlock()
		slog.Debug("PagerDuty event for missing Ring device information was already raised", "pagerduty_dedup_key", RingDiscoveryDedupKey())
		return
	}
	ringDiscoveryRaised = true
	ringDiscoveryIncidentMu.Unlock()

	if PagerDuty == nil {
		return
	}
	_, err := PagerDuty.Trigger(context.Background(), RingDiscoveryDedupKey(), AppName+": no Ring device information after MQTT discovery", DeviceName, "critical")
	if err != nil {
		slog.Error("Cannot update PagerDuty", "err", err)
	} else {
		slog.Info("Updated PagerDuty", "pagerduty_dedup_key", RingDiscoveryDedupKey(), "timeout_seconds", timeoutSeconds)
	}
}

func ResolveRingDiscoveryIncident() {
	ringDiscoveryIncidentMu.Lock()
	if !ringDiscoveryRaised {
		ringDiscoveryIncidentMu.Unlock()
		return
	}
	ringDiscoveryRaised = false
	ringDiscoveryIncidentMu.Unlock()

	if IsFeatureEnabled == nil || !IsFeatureEnabled("pager-duty-tickets") {
		slog.Warn("Not resolving PagerDuty event for Ring device information, disabled with feature flag", "feature_flag", "pager-duty-tickets")
		return
	}
	if PagerDuty == nil {
		return
	}
	_, err := PagerDuty.Resolve(context.Background(), RingDiscoveryDedupKey())
	if err != nil {
		slog.Error("Cannot update PagerDuty", "err", err)
	} else {
		slog.Info("Updated PagerDuty", "pagerduty_dedup_key", RingDiscoveryDedupKey())
	}
}

func ResetRingDiscoveryIncidentState() {
	ringDiscoveryIncidentMu.Lock()
	ringDiscoveryRaised = false
	ringDiscoveryIncidentMu.Unlock()
}
