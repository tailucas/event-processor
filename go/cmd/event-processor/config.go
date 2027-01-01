package main

import (
	"os"
	"strconv"
	"time"
)

type Config struct {
	GrpcAddr     string
	MetricsPort  string
	AppName      string
	DeviceName   string
}

func LoadConfig() Config {
	return Config{
		GrpcAddr:    envOr("GRPC_ADDR", "0.0.0.0:50051"),
		MetricsPort: envOr("METRICS_PORT", "9400"),
		AppName:     envOr("APP_NAME", "event-processor"),
		DeviceName:  envOr("DEVICE_NAME", ""),
	}
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

var _ = strconv.Atoi
var _ = time.Second
