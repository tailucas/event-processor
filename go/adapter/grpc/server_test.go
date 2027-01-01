package grpcadapter

import (
	"context"
	"net"
	"testing"

	configadapter "github.com/tailucas/event-processor/adapter/config"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	dev "github.com/tailucas/event-processor/domain/device"
	gen "github.com/tailucas/event-processor/internal/grpc/gen"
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
