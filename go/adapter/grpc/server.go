package grpcadapter

import (
	"context"

	amqp "github.com/rabbitmq/amqp091-go"

	"google.golang.org/grpc"

	configadapter "github.com/tailucas/event-processor/adapter/config"
	dev "github.com/tailucas/event-processor/domain/device"
	event "github.com/tailucas/event-processor/domain/event"
	gen "github.com/tailucas/event-processor/internal/grpc/gen"
)

// Server implements gen.EventProcessorServer.
type Server struct {
	gen.UnimplementedEventProcessorServer
	Devices      *dev.DeviceState
	RabbitConn   *amqp.Connection
	DeviceConfig *configadapter.DeviceConfig
}

func NewServer(devices *dev.DeviceState, rabbit *amqp.Connection, dc *configadapter.DeviceConfig) *Server {
	return &Server{Devices: devices, RabbitConn: rabbit, DeviceConfig: dc}
}

func (s *Server) Register(srv *grpc.Server) {
	gen.RegisterEventProcessorServer(srv, s)
}

func (s *Server) Ping(ctx context.Context, req *gen.PingRequest) (*gen.PingResponse, error) {
	return &gen.PingResponse{Status: "OK"}, nil
}

func (s *Server) GetDevices(ctx context.Context, req *gen.GetDevicesRequest) (*gen.GetDevicesResponse, error) {
	snaps := s.Devices.GetDevices()
	out := make([]*gen.DeviceSnapshot, 0, len(snaps))
	for i := range snaps {
		out = append(out, toProto(&snaps[i]))
	}
	return &gen.GetDevicesResponse{Devices: out}, nil
}

func (s *Server) RecordDeviceState(ctx context.Context, req *gen.RecordDeviceStateRequest) (*gen.RecordDeviceStateResponse, error) {
	if req.Device != nil {
		s.Devices.MergeSnapshot(fromProto(req.Device))
	}
	return &gen.RecordDeviceStateResponse{Ok: true}, nil
}

func (s *Server) InvalidateConfig(ctx context.Context, req *gen.InvalidateConfigRequest) (*gen.InvalidateConfigResponse, error) {
	if s.DeviceConfig != nil {
		s.DeviceConfig.InvalidateConfiguration(req.DeviceKey)
	}
	return &gen.InvalidateConfigResponse{DeviceKey: req.DeviceKey}, nil
}

func (s *Server) RequestSnapshot(ctx context.Context, req *gen.RequestSnapshotRequest) (*gen.RequestSnapshotResponse, error) {
	resp := &gen.RequestSnapshotResponse{}
	// camera keys path
	for _, ck := range req.CameraKeys {
		if ck == "" {
			continue
		}
		if s.DeviceConfig == nil {
			resp.Skipped = append(resp.Skipped, &gen.SnapshotEntry{DeviceKey: ck, Reason: "config_unavailable"})
			continue
		}
		outCfg, err := s.DeviceConfig.FetchOutputDeviceConfig(ck)
		if err != nil || outCfg == nil {
			resp.Skipped = append(resp.Skipped, &gen.SnapshotEntry{DeviceKey: ck, Reason: "unknown_camera"})
			continue
		}
		if outCfg.DeviceType != "camera" {
			resp.Skipped = append(resp.Skipped, &gen.SnapshotEntry{DeviceKey: outCfg.DeviceKey, Label: outCfg.DeviceLabel, Reason: "not_a_camera"})
			continue
		}
		if !boolVal(outCfg.DeviceEnabled) {
			resp.Skipped = append(resp.Skipped, &gen.SnapshotEntry{DeviceKey: outCfg.DeviceKey, Label: outCfg.DeviceLabel, Reason: "disabled"})
			continue
		}
		ok := event.PublishRequestedTrigger(s.RabbitConn, outCfg, "grpc")
		if !ok {
			resp.Skipped = append(resp.Skipped, &gen.SnapshotEntry{DeviceKey: outCfg.DeviceKey, Label: outCfg.DeviceLabel, Reason: "publish_failed"})
			continue
		}
		resp.Requested = append(resp.Requested, &gen.SnapshotEntry{DeviceKey: outCfg.DeviceKey, Label: outCfg.DeviceLabel})
	}
	return resp, nil
}

func boolVal(b *bool) bool {
	if b == nil {
		return false
	}
	return *b
}

func toProto(d *dev.DeviceSnapshot) *gen.DeviceSnapshot {
	p := &gen.DeviceSnapshot{
		DeviceKey:        d.DeviceKey,
		Component:        d.Component,
		LocationId:       d.LocationID,
		Label:            d.Label,
		Model:            d.Model,
		Availability:     d.Availability,
		BatteryStatus:    d.BatteryStatus,
		WirelessNetwork:  d.WirelessNetwork,
		TamperStatus:     d.TamperStatus,
		CommStatus:       d.CommStatus,
		LinkQuality:      d.LinkQuality,
		FirmwareStatus:   d.FirmwareStatus,
		DeviceReportedAt: d.DeviceReportedAt,
		LastSeen:         d.LastSeen,
		States:           d.States,
	}
	if d.BatteryLevel != nil {
		p.BatteryLevel = int32(*d.BatteryLevel)
	}
	if d.BatteryLife != nil {
		p.BatteryLife = int32(*d.BatteryLife)
	}
	if d.WirelessSignal != nil {
		p.WirelessSignal = int32(*d.WirelessSignal)
	}
	return p
}

func fromProto(p *gen.DeviceSnapshot) dev.DeviceSnapshot {
	d := dev.DeviceSnapshot{
		DeviceKey:        p.DeviceKey,
		Component:        p.Component,
		LocationID:       p.LocationId,
		Label:            p.Label,
		Model:            p.Model,
		Availability:     p.Availability,
		BatteryStatus:    p.BatteryStatus,
		WirelessNetwork:  p.WirelessNetwork,
		TamperStatus:     p.TamperStatus,
		CommStatus:       p.CommStatus,
		LinkQuality:      p.LinkQuality,
		FirmwareStatus:   p.FirmwareStatus,
		DeviceReportedAt: p.DeviceReportedAt,
		LastSeen:         p.LastSeen,
		States:           p.States,
	}
	if p.BatteryLevel != 0 {
		v := int(p.BatteryLevel)
		d.BatteryLevel = &v
	}
	if p.BatteryLife != 0 {
		v := int(p.BatteryLife)
		d.BatteryLife = &v
	}
	if p.WirelessSignal != 0 {
		v := int(p.WirelessSignal)
		d.WirelessSignal = &v
	}
	return d
}
