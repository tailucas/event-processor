package grpcadapter

import (
	"context"
	"net"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/test/bufconn"

	gen "github.com/tailucas/event-processor/internal/grpc/gen"
	dev "github.com/tailucas/event-processor/domain/device"
)

func TestPingAndGetDevices(t *testing.T) {
	ds := dev.NewDeviceState()
	ds.MergeSnapshot(dev.DeviceSnapshot{DeviceKey: "k1", Label: "Cam"})
	srv := NewServer(ds, nil, nil)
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
