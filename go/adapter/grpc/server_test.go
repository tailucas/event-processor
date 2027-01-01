package grpcadapter

import (
	"context"
	"net"
	"testing"

	configadapter "github.com/tailucas/event-processor/adapter/config"

	"google.golang.org/grpc"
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
