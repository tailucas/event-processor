package main

import (
	"context"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/getsentry/sentry-go"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	amqp "github.com/rabbitmq/amqp091-go"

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

var (
	credsProvider    *onepassword.Provider
	pagerDuty        *pd.Client
	pagerDutyKey     string
	appName          string
	deviceName       string
	featureFlagCache = make(map[string]bool)
)

func main() {
	cfg := LoadConfig()
	appName = cfg.AppName
	deviceName = cfg.DeviceName

	shutdown, err := telemetry.Init(context.Background(), appName)
	if err != nil {
		log.Printf("telemetry init: %v", err)
	}
	defer func() { _ = shutdown(context.Background()) }()

	// 1Password
	if os.Getenv("OP_CONNECT_HOST") != "" && os.Getenv("OP_CONNECT_TOKEN") != "" {
		client, err := connect.NewClientFromEnvironment()
		if err != nil {
			log.Printf("1password client: %v", err)
		} else {
			vault := os.Getenv("OP_VAULT")
			credsProvider = onepassword.NewProvider(client, vault)
			if vaults, err := credsProvider.ListVaults(); err == nil {
				log.Printf("1password vaults: %d", len(vaults))
				if len(vaults) == 0 {
					log.Fatalf("No credential vaults are available.")
				}
			} else {
				log.Printf("1password list vaults: %v", err)
			}
		}
	}
	// Sentry
	if credsProvider != nil {
		if dsn, err := credsProvider.GetField("Sentry", "dsn", appName); err == nil && dsn != "" {
			_ = sentry.Init(sentry.ClientOptions{Dsn: dsn, TracesSampleRate: 1.0})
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
		_, _ = pagerDuty.Resolve(context.Background(), appName)
	}

	devices := dev.NewDeviceState()
	m := metrics.New(appName, deviceName)
	metrics.SetDefault(m)
	m.PostMetric("startup", nil, nil)

	// Health probes stay available from the earliest point, including while
	// Ring discovery is awaited below.
	startHTTPHealthServer()

	rabbitHost := os.Getenv("RABBITMQ_SERVER_ADDRESS")
	if rabbitHost == "" {
		rabbitHost = "localhost"
	}
	rabbitConn, err := rabbitmq.Dial(rabbitmq.URL(rabbitHost))
	if err != nil {
		log.Printf("rabbitmq dial: %v", err)
	}
	var amqpConn *amqp.Connection
	if rabbitConn != nil {
		amqpConn = rabbitConn.Conn()
	}
	dc := configadapter.New(os.Getenv("CONFIG_HOST"), os.Getenv("CONFIG_HOST_PORT"))
	if os.Getenv("CONFIG_HOST") == "" {
		dc.Host = "localhost"
	}
	if os.Getenv("CONFIG_HOST_PORT") == "" {
		dc.Port = "8085"
	}
	dev.RingDeviceConfig = dc
	dev.RingDeviceState = devices
	ev.SetDeviceConfig(dc)
	controlExchangeName := envOr("MESSAGE_CONTROL_EXCHANGE_NAME", "home_automation_control")
	eventExchangeName := envOr("MESSAGE_EVENT_EXCHANGE_NAME", envOr("RABBITMQ_EXCHANGE", "home_automation"))
	expiration := envOr("MESSAGE_CONTROL_EXPIRY_MS", "60000")
	ev.Configure(controlExchangeName, expiration)

	// wait for Python config server
	configHost := dc.Host
	configPort := dc.Port
	ready := false
	httpClient := &http.Client{Timeout: 2 * time.Second}
	for !ready {
		resp, err := httpClient.Get(fmt.Sprintf("http://%s:%s/api/running", configHost, configPort))
		if err == nil && resp.StatusCode/100 == 2 {
			b := make([]byte, 10)
			n, _ := resp.Body.Read(b)
			resp.Body.Close()
			if string(b[:n]) == "true" {
				ready = true
			}
		}
		if !ready {
			time.Sleep(2 * time.Second)
		}
	}
	log.Printf("config server ready")

	mqttHost := os.Getenv("MQTT_SERVER_ADDRESS")
	if mqttHost == "" {
		mqttHost = "localhost"
	}
	mqttClient, mqttErr := mqtt.New(mqtt.BrokerURL(mqttHost), appName)
	if mqttErr != nil {
		log.Printf("mqtt connect: %v", mqttErr)
	}
	rd := dev.NewRingDiscovery()
	if mqttClient != nil {
		if err := mqttClient.Subscribe("#", makeMqttCallback(amqpConn, dc, m, rd, devices)); err != nil {
			log.Printf("mqtt subscribe: %v", err)
		}
		if isFeatureEnabled("send-home-assistant-discovery") {
			_ = mqttClient.Publish("homeassistant/status", []byte("online"))
		}
		rd.MarkDiscoveryRequested()
	}

	srv := grpc.NewServer()
	grpcadapter.NewServer(devices, amqpConn, dc, mqttClient).Register(srv)

	lis, err := net.Listen("tcp", cfg.GrpcAddr)
	if err != nil {
		log.Fatalf("listen: %v", err)
	}
	go func() {
		if err := srv.Serve(lis); err != nil {
			log.Fatalf("grpc serve: %v", err)
		}
	}()

	http.Handle("/metrics", promhttp.HandlerFor(m.Registry(), promhttp.HandlerOpts{}))
	go func() {
		log.Printf("metrics listening on :%s", cfg.MetricsPort)
		if err := http.ListenAndServe(":"+cfg.MetricsPort, nil); err != nil {
			log.Printf("metrics: %v", err)
		}
	}()

	startRabbitConsumer(amqpConn, dc, m, eventExchangeName)

	// Ring discovery
	ringTimeoutSec := 120
	if v := os.Getenv("RING_DISCOVERY_TIMEOUT_SECONDS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			ringTimeoutSec = n
		}
	}
	ringRequired := os.Getenv("RING_DISCOVERY_REQUIRED") == "true"
	if ringTimeoutSec > 0 {
		ok := processor.AwaitRingDeviceInformation(rd, ringTimeoutSec)
		if !ok {
			log.Printf("No Ring device information after MQTT discovery")
			if ringRequired {
				log.Fatalf("Exiting, Ring device information is required")
			}
			go func() {
				if rd.AwaitInformation(12 * time.Hour) {
					log.Printf("Ring device information arrived after startup check")
					processor.ResolveRingDiscoveryIncident()
				}
			}()
		} else {
			log.Printf("Ring device information is available")
		}
	}

	go func() {
		for {
			time.Sleep(30 * time.Second)
			entries, _ := os.ReadDir("/proc/self/fd")
			open := float64(len(entries))
			var max float64 = -1
			var rlim syscall.Rlimit
			if err := syscall.Getrlimit(syscall.RLIMIT_NOFILE, &rlim); err == nil {
				max = float64(rlim.Cur)
			}
			m.PostFD(open, max)
			log.Printf("open_fds=%d", len(entries))
		}
	}()
	fmt.Printf("event-processor (go) started grpc=%s metrics=%s\n", cfg.GrpcAddr, cfg.MetricsPort)
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	<-sigCh
	log.Printf("Shutting down")
	if mqttClient != nil {
		mqttClient.Disconnect()
	}
	if rabbitConn != nil {
		_ = rabbitConn.Close()
	}
	srv.GracefulStop()
	if pagerDuty != nil && isFeatureEnabled("pager-duty-tickets") {
		severity := "info"
		_, _ = pagerDuty.Trigger(context.Background(), appName, appName+" shutdown", deviceName, severity)
	}
	if credsProvider != nil {
		credsProvider.Close()
	}
	_ = shutdown(context.Background())
	sentry.Flush(2 * time.Second)
	os.Exit(0)
}

func isFeatureEnabled(name string) bool {
	if cached, ok := featureFlagCache[name]; ok {
		return cached
	}
	if credsProvider == nil {
		return false
	}
	val, err := credsProvider.GetField("flags", "value", name)
	if err != nil {
		return false
	}
	res := val == "true" || val == "1"
	featureFlagCache[name] = res
	return res
}
