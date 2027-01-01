package main

import (
	"encoding/json"
	"net/http"
	"os"
	"strconv"
	"time"
)

// newHTTPHealthMux builds the HTTP surface served on the legacy Java port.
// It keeps the health probes available when the Go processor replaces Java.
func newHTTPHealthMux() *http.ServeMux {
	mux := http.NewServeMux()
	handler := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "UP"})
	}
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("OK"))
	})
	mux.HandleFunc("/api/ping", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("OK"))
	})
	mux.HandleFunc("/api/running", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(true)
	})
	mux.HandleFunc("/healthz", handler)
	mux.HandleFunc("/livez", handler)
	mux.HandleFunc("/readyz", handler)
	mux.HandleFunc("/actuator/health", handler)
	return mux
}

func startHTTPHealthServer() *http.Server {
	port := 8085
	if v := os.Getenv("HTTP_PORT"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			port = n
		}
	}
	return &http.Server{
		Addr:              ":" + strconv.Itoa(port),
		Handler:           newHTTPHealthMux(),
		ReadHeaderTimeout: 5 * time.Second,
	}
}
