package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"syscall"
	"time"

	"google.golang.org/grpc"

	"github.com/tailucas/event-processor/adapter/metrics"
	dev "github.com/tailucas/event-processor/domain/device"
	"github.com/tailucas/event-processor/processor"
)

func serveHTTP(ctx context.Context, srv *http.Server, name string) error {
	errCh := make(chan error, 1)
	go func() {
		slog.Info("HTTP server listening", "name", name, "addr", srv.Addr)
		errCh <- srv.ListenAndServe()
	}()
	select {
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("%s server: %w", name, err)
		}
		return nil
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		shutdownErr := srv.Shutdown(shutdownCtx)
		serveErr := <-errCh
		if shutdownErr != nil {
			return fmt.Errorf("%s shutdown: %w", name, shutdownErr)
		}
		if serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			return fmt.Errorf("%s server: %w", name, serveErr)
		}
		return nil
	}
}

func serveGRPC(ctx context.Context, srv *grpc.Server, lis net.Listener) error {
	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.Serve(lis)
	}()
	select {
	case err := <-errCh:
		if err != nil && !errors.Is(err, grpc.ErrServerStopped) {
			return fmt.Errorf("grpc serve: %w", err)
		}
		return nil
	case <-ctx.Done():
		done := make(chan struct{})
		go func() {
			srv.GracefulStop()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			slog.Warn("gRPC graceful shutdown timed out; forcing stop")
			srv.Stop()
			<-done
		}
		serveErr := <-errCh
		if serveErr != nil && !errors.Is(serveErr, grpc.ErrServerStopped) {
			return fmt.Errorf("grpc serve: %w", serveErr)
		}
		return nil
	}
}

func waitForConfigServer(ctx context.Context, host, port string) error {
	client := &http.Client{Timeout: 2 * time.Second}
	url := fmt.Sprintf("http://%s:%s/api/running", host, port)
	for {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return err
		}
		resp, err := client.Do(req)
		if err == nil {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 16))
			resp.Body.Close()
			if resp.StatusCode/100 == 2 && strings.TrimSpace(string(body)) == "true" {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
}

func runFDMetrics(ctx context.Context, m *metrics.Metrics) error {
	post := func() {
		entries, err := os.ReadDir("/proc/self/fd")
		if err != nil {
			return
		}
		open := float64(len(entries))
		var max float64 = -1
		var rlim syscall.Rlimit
		if err := syscall.Getrlimit(syscall.RLIMIT_NOFILE, &rlim); err == nil {
			max = float64(rlim.Cur)
		}
		m.PostFD(open, max)
		slog.Debug("File descriptor metrics", "open_fds", len(entries))
	}
	post()
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			post()
		}
	}
}

func runRingDiscovery(ctx context.Context, rd *dev.RingDiscovery, timeoutSeconds int, required bool) error {
	if timeoutSeconds <= 0 {
		processor.AwaitRingDeviceInformationContext(ctx, rd, timeoutSeconds)
		return nil
	}
	if processor.AwaitRingDeviceInformationContext(ctx, rd, timeoutSeconds) {
		return nil
	}
	if ctx.Err() != nil {
		return nil
	}
	slog.Error("No Ring device information after MQTT discovery", "timeout_seconds", timeoutSeconds)
	if required {
		return errors.New("Ring device information is required")
	}
	if rd.AwaitInformationContext(ctx, 12*time.Hour) {
		slog.Info("Ring device information arrived after startup check")
		processor.ResolveRingDiscoveryIncident()
	}
	return nil
}
