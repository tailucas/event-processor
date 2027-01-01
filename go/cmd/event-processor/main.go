package main

import (
	"context"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"

	"github.com/prometheus/client_golang/prometheus/promhttp"

	amqp "github.com/rabbitmq/amqp091-go"

	configadapter "github.com/tailucas/event-processor/adapter/config"
	grpcadapter "github.com/tailucas/event-processor/adapter/grpc"
	"github.com/tailucas/event-processor/adapter/metrics"
	"github.com/tailucas/event-processor/adapter/mqtt"
	"github.com/tailucas/event-processor/adapter/rabbitmq"
	"github.com/tailucas/event-processor/adapter/telemetry"
	dev "github.com/tailucas/event-processor/domain/device"

	"google.golang.org/grpc"
)

func main() {
	cfg := LoadConfig()
	shutdown, err := telemetry.Init(context.Background(), cfg.AppName)
	if err != nil {
		log.Printf("telemetry init: %v", err)
	}
	defer func() { _ = shutdown(context.Background()) }()

	devices := dev.NewDeviceState()
	m := metrics.New(cfg.AppName, cfg.DeviceName)

	rabbitHost := os.Getenv("RABBITMQ_SERVER_ADDRESS")
	if rabbitHost == "" { rabbitHost = "localhost" }
	rabbitConn, _ := rabbitmq.Dial(rabbitmq.URL(rabbitHost))
	var amqpConn *amqp.Connection
	if rabbitConn != nil { amqpConn = rabbitConn.Conn() }
	dc := configadapter.New(os.Getenv("CONFIG_HOST"), os.Getenv("CONFIG_HOST_PORT"))
	if os.Getenv("CONFIG_HOST") == "" { dc.Host = "localhost" }
	if os.Getenv("CONFIG_HOST_PORT") == "" { dc.Port = "8085" }

	mqttHost := os.Getenv("MQTT_SERVER_ADDRESS")
	if mqttHost == "" { mqttHost = "localhost" }
	mqttClient, _ := mqtt.New(mqtt.BrokerURL(mqttHost), cfg.AppName)
	if mqttClient != nil {
		_ = mqttClient.Subscribe("#", makeMqttCallback(amqpConn, dc, m))
	}

	srv := grpc.NewServer()
	grpcadapter.NewServer(devices, amqpConn, dc).Register(srv)

	lis, err := net.Listen("tcp", cfg.GrpcAddr)
	if err != nil {
		log.Fatalf("listen: %v", err)
	}
	go func() {
		if err := srv.Serve(lis); err != nil {
			log.Fatalf("grpc serve: %v", err)
		}
	}()

	// metrics
	http.Handle("/metrics", promhttp.HandlerFor(m.Registry(), promhttp.HandlerOpts{}))
	go func() {
		log.Printf("metrics listening on :%s", cfg.MetricsPort)
		if err := http.ListenAndServe(":"+cfg.MetricsPort, nil); err != nil {
			log.Printf("metrics: %v", err)
		}
	}()

	_ = mqtt.BrokerURL
	fmt.Printf("event-processor (go) started grpc=%s metrics=%s\n", cfg.GrpcAddr, cfg.MetricsPort)
	select {}
}
