package grpcadapter

import (
	"context"
	"net"
	"sync"
	"testing"

	configadapter "github.com/tailucas/event-processor/adapter/config"
	dev "github.com/tailucas/event-processor/domain/device"
	gen "github.com/tailucas/event-processor/internal/grpc/gen"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
)

func TestPingAndGetDevices(t *testing.T) {
	ds := dev.NewDeviceState()
	ds.MergeSnapshot(dev.DeviceSnapshot{DeviceKey: "k1", Label: "Cam"})
	srv := NewServer(ds, nil, nil, nil)
	lis := bufconn.Listen(1024 * 1024)
	gs := grpc.NewServer()
	srv.Register(gs)
	go gs.Serve(lis)
	defer gs.Stop()
	conn, err := grpc.DialContext(context.Background(), "bufnet", grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) {
		return lis.Dial()
	}), grpc.WithInsecure())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	client := gen.NewEventProcessorClient(conn)
	resp, err := client.Ping(context.Background(), &gen.PingRequest{})
	if err != nil || resp.Status != "OK" {
		t.Fatalf("ping: %v %v", err, resp)
	}
	devs, err := client.GetDevices(context.Background(), &gen.GetDevicesRequest{})
	if err != nil || len(devs.Devices) != 1 {
		t.Fatalf("devices: %v %d", err, len(devs.Devices))
	}
}

func TestRecordAndInvalidate(t *testing.T) {
	ds := dev.NewDeviceState()
	dc := configadapter.New("localhost", "0")
	srv := NewServer(ds, nil, dc, nil)
	lis := bufconn.Listen(1024 * 1024)
	gs := grpc.NewServer()
	srv.Register(gs)
	go gs.Serve(lis)
	defer gs.Stop()
	conn, _ := grpc.DialContext(context.Background(), "bufnet", grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) { return lis.Dial() }), grpc.WithInsecure())
	defer conn.Close()
	client := gen.NewEventProcessorClient(conn)
	_, err := client.RecordDeviceState(context.Background(), &gen.RecordDeviceStateRequest{Device: &gen.DeviceSnapshot{DeviceKey: "k1", Label: "Cam"}})
	if err != nil {
		t.Fatal(err)
	}
	devs, _ := client.GetDevices(context.Background(), &gen.GetDevicesRequest{})
	if len(devs.Devices) != 1 {
		t.Fatalf("len=%d", len(devs.Devices))
	}
	_, err = client.InvalidateConfig(context.Background(), &gen.InvalidateConfigRequest{DeviceKey: "k1"})
	if err != nil {
		t.Fatal(err)
	}
}

func newTestClient(t *testing.T, ds *dev.DeviceState, dc *configadapter.DeviceConfig) (gen.EventProcessorClient, func()) {
	t.Helper()
	srv := NewServer(ds, nil, dc, nil)
	lis := bufconn.Listen(1024 * 1024)
	gs := grpc.NewServer()
	srv.Register(gs)
	go gs.Serve(lis)
	conn, err := grpc.DialContext(context.Background(), "bufnet", grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) {
		return lis.Dial()
	}), grpc.WithInsecure())
	if err != nil {
		t.Fatal(err)
	}
	return gen.NewEventProcessorClient(conn), func() { conn.Close(); gs.Stop() }
}

func TestRequestSnapshotUnknownDeviceNotFound(t *testing.T) {
	ds := dev.NewDeviceState()
	client, done := newTestClient(t, ds, nil)
	defer done()
	_, err := client.RequestSnapshot(context.Background(), &gen.RequestSnapshotRequest{DeviceKey: "nope"})
	if status.Code(err) != codes.NotFound {
		t.Fatalf("err=%v", err)
	}
}

func TestRequestSnapshotRingDevices(t *testing.T) {
	ds := dev.NewDeviceState()
	ds.MergeSnapshot(dev.DeviceSnapshot{DeviceKey: "cam-1", Component: "camera", LocationID: "loc-1", Label: "Front Gate", Availability: "ONLINE"})
	ds.MergeSnapshot(dev.DeviceSnapshot{DeviceKey: "cam-2", Component: "camera", LocationID: "loc-1", Label: "Patio", Availability: "offline"})
	ds.MergeSnapshot(dev.DeviceSnapshot{DeviceKey: "alarm-1", Component: "alarm", LocationID: "loc-1", Label: "Alarm"})
	client, done := newTestClient(t, ds, nil)
	defer done()

	// explicit non-camera
	resp, err := client.RequestSnapshot(context.Background(), &gen.RequestSnapshotRequest{DeviceKey: "alarm-1"})
	if err != nil || len(resp.Skipped) != 1 || resp.Skipped[0].Reason != "not_a_camera" {
		t.Fatalf("resp=%v err=%v", resp, err)
	}
	// offline camera
	resp, err = client.RequestSnapshot(context.Background(), &gen.RequestSnapshotRequest{DeviceKey: "cam-2"})
	if err != nil || len(resp.Skipped) != 1 || resp.Skipped[0].Reason != "offline" {
		t.Fatalf("resp=%v err=%v", resp, err)
	}
	// online camera but no MQTT -> publish failed
	resp, err = client.RequestSnapshot(context.Background(), &gen.RequestSnapshotRequest{DeviceKey: "cam-1"})
	if err != nil || len(resp.Skipped) != 1 || resp.Skipped[0].Reason != "publish_failed" {
		t.Fatalf("resp=%v err=%v", resp, err)
	}
	// bare command skips non-cameras and reports offline camera only
	resp, err = client.RequestSnapshot(context.Background(), &gen.RequestSnapshotRequest{})
	if err != nil || len(resp.Skipped) != 2 {
		t.Fatalf("resp=%v err=%v", resp, err)
	}
}

type fakeMQTTPublisher struct {
	mu     sync.Mutex
	topics []string
}

func (f *fakeMQTTPublisher) Publish(topic string, payload []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.topics = append(f.topics, topic)
	return nil
}

func TestRequestSnapshotPublishesAndRateLimits(t *testing.T) {
	ds := dev.NewDeviceState()
	ds.MergeSnapshot(dev.DeviceSnapshot{DeviceKey: "cam-1", Component: "camera", LocationID: "loc-1", Label: "Front Gate", Availability: "online"})
	pub := &fakeMQTTPublisher{}
	client, done := newTestClientWithPublisher(t, ds, pub)
	defer done()
	resp, err := client.RequestSnapshot(context.Background(), &gen.RequestSnapshotRequest{DeviceKey: "cam-1"})
	if err != nil || len(resp.Requested) != 1 || resp.Requested[0].Label != "Front Gate" {
		t.Fatalf("resp=%v err=%v", resp, err)
	}
	resp2, err := client.RequestSnapshot(context.Background(), &gen.RequestSnapshotRequest{DeviceKey: "cam-1"})
	if err != nil || len(resp2.Skipped) != 1 || resp2.Skipped[0].Reason != "recently_requested" {
		t.Fatalf("resp2=%v err=%v", resp2, err)
	}
	if len(pub.topics) != 1 || pub.topics[0] != "ring/loc-1/camera/cam-1/take_snapshot/command" {
		t.Fatalf("topics=%v", pub.topics)
	}
}

func TestRequestSnapshotConcurrentRespectsWindow(t *testing.T) {
	ds := dev.NewDeviceState()
	ds.MergeSnapshot(dev.DeviceSnapshot{DeviceKey: "cam-1", Component: "camera", LocationID: "loc-1", Label: "Front Gate", Availability: "online"})
	pub := &fakeMQTTPublisher{}
	client, done := newTestClientWithPublisher(t, ds, pub)
	defer done()
	var wg sync.WaitGroup
	requested := 0
	var mu sync.Mutex
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			resp, err := client.RequestSnapshot(context.Background(), &gen.RequestSnapshotRequest{DeviceKey: "cam-1"})
			if err == nil && len(resp.Requested) == 1 {
				mu.Lock()
				requested++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if requested != 1 {
		t.Fatalf("expected exactly 1 requested, got %d", requested)
	}
}

func TestTraceUnaryInterceptorExtractsRemoteParent(t *testing.T) {
	otel.SetTracerProvider(sdktrace.NewTracerProvider())
	otel.SetTextMapPropagator(propagation.TraceContext{})
	interceptor := TraceUnaryInterceptor()
	traceID := "4bf92f3577b34da6a3ce929d0e0e4736"
	spanID := "00f067aa0ba902b7"
	ctx := metadata.NewIncomingContext(context.Background(), metadata.Pairs("traceparent", "00-"+traceID+"-"+spanID+"-01"))
	_, err := interceptor(ctx, &gen.PingRequest{}, &grpc.UnaryServerInfo{FullMethod: "/eventprocessor.EventProcessor/Ping"}, func(ctx context.Context, req interface{}) (interface{}, error) {
		sc := trace.SpanContextFromContext(ctx)
		if !sc.IsValid() || sc.TraceID().String() != traceID {
			t.Fatalf("span context=%v", sc)
		}
		return &gen.PingResponse{Status: "OK"}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func newTestClientWithPublisher(t *testing.T, ds *dev.DeviceState, pub MQTTPublisher) (gen.EventProcessorClient, func()) {
	t.Helper()
	srv := NewServer(ds, nil, nil, pub)
	lis := bufconn.Listen(1024 * 1024)
	gs := grpc.NewServer(grpc.UnaryInterceptor(TraceUnaryInterceptor()))
	srv.Register(gs)
	go gs.Serve(lis)
	conn, err := grpc.DialContext(context.Background(), "bufnet", grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) {
		return lis.Dial()
	}), grpc.WithInsecure())
	if err != nil {
		t.Fatal(err)
	}
	return gen.NewEventProcessorClient(conn), func() { conn.Close(); gs.Stop() }
}
