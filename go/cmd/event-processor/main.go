package main

import (
	"context"
	"errors"
	"log"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/getsentry/sentry-go"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"golang.org/x/sync/errgroup"

	connect "github.com/1Password/connect-sdk-go/connect"
	pd "github.com/tailucas/event-processor/adapter/alerting/pagerduty"
	configadapter "github.com/tailucas/event-processor/adapter/config"
	grpcadapter "github.com/tailucas/event-processor/adapter/grpc"
	"github.com/tailucas/event-processor/adapter/metrics"
	"github.com/tailucas/event-processor/adapter/mqtt"
	"github.com/tailucas/event-processor/adapter/rabbitmq"
	onepassword "github.com/tailucas/event-processor/adapter/secrets/onepassword"
	"github.com/tailucas/event-processor/adapter/telemetry"
	dev "github.com/tailucas/event-processor/domain/device"
	ev "github.com/tailucas/event-processor/domain/event"
	"github.com/tailucas/event-processor/processor"

	"google.golang.org/grpc"
)

var flagLookup = func(name string) (string, error) {
	if credsProvider == nil {
		return "", errors.New("no credential provider")
	}
	return credsProvider.GetField("flags", "value", name)
}

var (
	credsProvider    *onepassword.Provider
	pagerDuty        *pd.Client
	pagerDutyKey     string
	appName          string
	deviceName       string
	featureFlagMu    sync.RWMutex
	featureFlagCache = make(map[string]bool)
)

func main() {
	if err := run(); err != nil {
		log.Fatalf("event-processor: %v", err)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	cfg := LoadConfig()
	appName = cfg.AppName
	deviceName = cfg.DeviceName

	shutdownTelemetry, err := telemetry.Init(ctx, appName)
	if err != nil {
		slog.Error("Telemetry initialization failed; continuing without traces", "err", err)
		shutdownTelemetry = func(context.Context) error { return nil }
	}
	defer func() {
		if shutdownTelemetry != nil {
			_ = shutdownTelemetry(context.Background())
		}
	}()

	// 1Password
	opHost := onepassword.ReadSecretOrEnv("OP_CONNECT_HOST")
	opToken := onepassword.ReadSecretOrEnv("OP_CONNECT_TOKEN")
	if opHost != "" && opToken != "" {
		client := connect.NewClient(opHost, opToken)
		vault := onepassword.ReadSecretOrEnv("OP_VAULT")
		credsProvider = onepassword.NewProvider(client, vault)
		if vaults, err := credsProvider.ListVaults(); err == nil {
			slog.Info("1Password connected", "vault_count", len(vaults))
			if len(vaults) == 0 {
				return errNoCredentialVaults
			}
		} else {
			slog.Error("Cannot list 1Password vaults", "err", err)
		}
	} else {
		slog.Warn("No 1Password credentials available; credential-dependent features are disabled")
	}
	// Sentry
	if credsProvider != nil {
		if dsn, err := credsProvider.GetField("Sentry", "dsn", appName); err == nil && dsn != "" {
			if err := sentry.Init(sentry.ClientOptions{Dsn: dsn, TracesSampleRate: 1.0}); err != nil {
				slog.Error("Cannot initialize Sentry", "err", err)
			}
		}
	}
	// PagerDuty
	if credsProvider != nil {
		if key, err := credsProvider.GetField("PagerDuty", "routing_key", appName); err == nil {
			pagerDutyKey = key
			pagerDuty = pd.NewClient(key)
		}
	}
	ev.ConfigurePagerDuty(pagerDuty, pagerDutyKey, appName, deviceName, isFeatureEnabled)
	processor.SetPagerDuty(pagerDuty, pagerDutyKey, appName, deviceName, isFeatureEnabled)
	// Resolve PagerDuty at startup, mirroring Java EventProcessor.main
	if pagerDuty != nil && isFeatureEnabled("pager-duty-tickets") {
		if _, err := pagerDuty.Resolve(context.Background(), appName); err != nil {
			slog.Error("Cannot update PagerDuty", "err", err)
			sentry.CaptureException(err)
		}
	}

	devices := dev.NewDeviceState()
	m := metrics.New(appName, deviceName)
	metrics.SetDefault(m)
	m.PostMetric("startup", nil, nil)

	dc := configadapter.New(os.Getenv("CONFIG_HOST"), os.Getenv("CONFIG_HOST_PORT"))
	if dc.Host == "" {
		dc.Host = "localhost"
	}
	if dc.Port == "" {
		dc.Port = "8085"
	}
	dev.RingDeviceConfig = dc
	dev.RingDeviceState = devices
	ev.SetDeviceConfig(dc)
	controlExchangeName := envOr("MESSAGE_CONTROL_EXCHANGE_NAME", "home_automation_control")
	eventExchangeName := envOr("MESSAGE_EVENT_EXCHANGE_NAME", envOr("RABBITMQ_EXCHANGE", "home_automation"))
	expiration := envOr("MESSAGE_CONTROL_EXPIRY_MS", "60000")
	ev.Configure(controlExchangeName, expiration)
	broker := rabbitmq.NewBroker()

	g, gctx := errgroup.WithContext(ctx)

	healthSrv := startHTTPHealthServer()
	g.Go(func() error { return serveHTTP(gctx, healthSrv, "health") })

	metricsMux := http.NewServeMux()
	metricsMux.Handle("/metrics", promhttp.HandlerFor(m.Registry(), promhttp.HandlerOpts{}))
	metricsSrv := &http.Server{
		Addr:              ":" + cfg.MetricsPort,
		Handler:           metricsMux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	g.Go(func() error { return serveHTTP(gctx, metricsSrv, "metrics") })

	if err := waitForConfigServer(gctx, dc.Host, dc.Port); err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return err
	}
	slog.Info("Config server ready")

	mqttHost := os.Getenv("MQTT_SERVER_ADDRESS")
	if mqttHost == "" {
		mqttHost = "localhost"
	}
	mqttClient, mqttErr := mqtt.New(mqtt.BrokerURL(mqttHost), appName)
	if mqttErr != nil {
		slog.Error("Cannot create MQTT client", "err", mqttErr)
	}
	rd := dev.NewRingDiscovery()
	if mqttClient != nil {
		callback := makeMqttCallback(broker, dc, m, rd, devices)
		if err := mqttClient.Subscribe("#", callback); err != nil {
			slog.Error("MQTT subscribe failed", "err", err)
		}
		if isFeatureEnabled("send-home-assistant-discovery") {
			mqttClient.OnConnect(func() {
				if err := mqttClient.Publish("homeassistant/status", []byte("online")); err != nil {
					slog.Error("Cannot publish Home Assistant discovery message", "err", err)
				}
			})
		}
		mqttClient.OnConnect(func() { rd.MarkDiscoveryRequested() })
	}

	srv := grpc.NewServer(grpc.UnaryInterceptor(grpcadapter.TraceUnaryInterceptor()))
	grpcadapter.NewServer(devices, broker, dc, mqttClient).Register(srv)

	lis, err := net.Listen("tcp", cfg.GrpcAddr)
	if err != nil {
		return err
	}
	g.Go(func() error { return serveGRPC(gctx, srv, lis) })

	rabbitHost := os.Getenv("RABBITMQ_SERVER_ADDRESS")
	if rabbitHost == "" {
		rabbitHost = "localhost"
	}
	g.Go(func() error {
		return runRabbitConsumer(gctx, broker, rabbitmq.URL(rabbitHost), dc, m, eventExchangeName)
	})

	// Ring discovery
	ringTimeoutSec := 120
	if v := os.Getenv("RING_DISCOVERY_TIMEOUT_SECONDS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			ringTimeoutSec = n
		}
	}
	ringRequired := os.Getenv("RING_DISCOVERY_REQUIRED") == "true"
	g.Go(func() error { return runRingDiscovery(gctx, rd, ringTimeoutSec, ringRequired) })
	g.Go(func() error { return runFDMetrics(gctx, m) })

	slog.Info("Event processor started", "grpc_addr", cfg.GrpcAddr, "metrics_port", cfg.MetricsPort, "exchange", controlExchangeName)
	waitErr := g.Wait()

	// Shutdown order: listeners and workers have drained; now close adapters.
	if mqttClient != nil {
		mqttClient.Disconnect()
	}
	if err := broker.Close(); err != nil {
		slog.Warn("During closing of RabbitMQ connection", "err", err)
	}
	if pagerDuty != nil && isFeatureEnabled("pager-duty-tickets") {
		if _, err := pagerDuty.Trigger(context.Background(), appName, appName+" shutdown", deviceName, "info"); err != nil {
			slog.Error("Cannot update PagerDuty", "err", err)
		}
	}
	if credsProvider != nil {
		credsProvider.Close()
	}
	if err := shutdownTelemetry(context.Background()); err != nil {
		slog.Warn("Error closing OpenTelemetry SDK", "err", err)
	}
	shutdownTelemetry = nil
	sentry.Flush(2 * time.Second)
	if sentryClient := sentry.CurrentHub().Client(); sentryClient != nil {
		sentryClient.Close()
	}
	return waitErr
}

var errNoCredentialVaults = errors.New("No credential vaults are available.")

func isFeatureEnabled(name string) bool {
	featureFlagMu.RLock()
	cached, ok := featureFlagCache[name]
	featureFlagMu.RUnlock()
	if ok {
		return cached
	}
	val, err := flagLookup(name)
	if err != nil {
		return false
	}
	res := val == "true" || val == "1"
	featureFlagMu.Lock()
	featureFlagCache[name] = res
	featureFlagMu.Unlock()
	return res
}
