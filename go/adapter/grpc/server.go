package grpcadapter

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	configadapter "github.com/tailucas/event-processor/adapter/config"
	dev "github.com/tailucas/event-processor/domain/device"
	event "github.com/tailucas/event-processor/domain/event"
	gen "github.com/tailucas/event-processor/internal/grpc/gen"
)

// ChannelOpener is the subset of the RabbitMQ broker needed for publishing.
type ChannelOpener interface {
	Channel() (*amqp.Channel, error)
}

// MQTTPublisher is the subset of the MQTT adapter used for Ring commands.
type MQTTPublisher interface {
	Publish(topic string, payload []byte) error
}

// Server implements gen.EventProcessorServer.
type Server struct {
	gen.UnimplementedEventProcessorServer
	Devices      *dev.DeviceState
	RabbitConn   ChannelOpener
	DeviceConfig *configadapter.DeviceConfig
	MQTTClient   MQTTPublisher
	lastRequests map[string]time.Time
	lastMu       sync.Mutex
}

// TraceUnaryInterceptor extracts W3C trace context from gRPC metadata and
// creates a server span for every RPC.
func TraceUnaryInterceptor() grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req interface{}, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (interface{}, error) {
		md, ok := metadata.FromIncomingContext(ctx)
		if ok {
			carrier := map[string]string{}
			for _, key := range []string{"traceparent", "baggage"} {
				if values := md.Get(key); len(values) > 0 {
					carrier[key] = values[0]
				}
			}
			if len(carrier) > 0 {
				ctx = otel.GetTextMapPropagator().Extract(ctx, metadataCarrier(carrier))
			}
		}
		ctx, span := otel.Tracer("event-processor").Start(ctx, info.FullMethod, trace.WithSpanKind(trace.SpanKindServer))
		defer span.End()
		return handler(ctx, req)
	}
}

type metadataCarrier map[string]string

func (c metadataCarrier) Get(key string) string { return c[key] }
func (c metadataCarrier) Set(key, value string) { c[key] = value }
func (c metadataCarrier) Keys() []string {
	keys := make([]string, 0, len(c))
	for k := range c {
		keys = append(keys, k)
	}
	return keys
}

func NewServer(devices *dev.DeviceState, rabbit ChannelOpener, dc *configadapter.DeviceConfig, mqttPublisher MQTTPublisher) *Server {
	return &Server{Devices: devices, RabbitConn: rabbit, DeviceConfig: dc, MQTTClient: mqttPublisher, lastRequests: make(map[string]time.Time)}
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
	if req.DeviceKey == "" {
		for _, d := range s.Devices.GetDevices() {
			if d.Component == "camera" {
				s.requestRingSnapshot(d, resp, ctx)
			}
		}
	} else {
		var found *dev.DeviceSnapshot
		for i := range s.Devices.GetDevices() {
			d := s.Devices.GetDevices()[i]
			if d.DeviceKey == req.DeviceKey {
				found = &d
				break
			}
		}
		if found == nil {
			return nil, status.Errorf(codes.NotFound, "No such device %s", req.DeviceKey)
		}
		s.requestRingSnapshot(*found, resp, ctx)
	}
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
		label := outCfg.GetDeviceLabel()
		if !strings.EqualFold(outCfg.DeviceType, "camera") {
			resp.Skipped = append(resp.Skipped, &gen.SnapshotEntry{DeviceKey: outCfg.DeviceKey, Label: label, Reason: "not_a_camera"})
			continue
		}
		if !outCfg.IsDeviceEnabled() {
			resp.Skipped = append(resp.Skipped, &gen.SnapshotEntry{DeviceKey: outCfg.DeviceKey, Label: label, Reason: "disabled"})
			continue
		}
		if s.RabbitConn == nil {
			resp.Skipped = append(resp.Skipped, &gen.SnapshotEntry{DeviceKey: outCfg.DeviceKey, Label: label, Reason: "publish_failed"})
			continue
		}
		ch, err := s.RabbitConn.Channel()
		if err != nil {
			resp.Skipped = append(resp.Skipped, &gen.SnapshotEntry{DeviceKey: outCfg.DeviceKey, Label: label, Reason: "publish_failed"})
			continue
		}
		ok := event.PublishRequestedTrigger(ctx, ch, outCfg, "grpc")
		ch.Close()
		if !ok {
			resp.Skipped = append(resp.Skipped, &gen.SnapshotEntry{DeviceKey: outCfg.DeviceKey, Label: label, Reason: "publish_failed"})
			continue
		}
		resp.Requested = append(resp.Requested, &gen.SnapshotEntry{DeviceKey: outCfg.DeviceKey, Label: label})
		dev.RememberSnapshot(outCfg.DeviceKey, ctx)
	}
	slog.Info("Snapshot request handled", "device_key", req.DeviceKey, "requested_count", len(resp.Requested), "skipped_count", len(resp.Skipped))
	return resp, nil
}

const onDemandMinInterval = 10 * time.Second

func (s *Server) requestRingSnapshot(device dev.DeviceSnapshot, resp *gen.RequestSnapshotResponse, ctx context.Context) {
	label := device.Label
	if label == "" {
		label = device.DeviceKey
	}
	if !strings.EqualFold(device.Component, "camera") {
		resp.Skipped = append(resp.Skipped, &gen.SnapshotEntry{DeviceKey: device.DeviceKey, Label: label, Reason: "not_a_camera"})
		return
	}
	if strings.EqualFold(device.Availability, "offline") {
		resp.Skipped = append(resp.Skipped, &gen.SnapshotEntry{DeviceKey: device.DeviceKey, Label: label, Reason: "offline"})
		return
	}
	if device.LocationID == "" {
		resp.Skipped = append(resp.Skipped, &gen.SnapshotEntry{DeviceKey: device.DeviceKey, Label: label, Reason: "unknown_location"})
		return
	}
	s.lastMu.Lock()
	prev, existed := s.lastRequests[device.DeviceKey]
	now := time.Now()
	if existed && now.Sub(prev) < onDemandMinInterval {
		s.lastMu.Unlock()
		retry := int64((onDemandMinInterval - now.Sub(prev)).Seconds())
		resp.Skipped = append(resp.Skipped, &gen.SnapshotEntry{DeviceKey: device.DeviceKey, Label: label, Reason: "recently_requested", RetryAfterSeconds: &retry})
		return
	}
	// Reserve the timestamp before releasing the lock so concurrent requests
	// cannot both pass the 10-second window check.
	s.lastRequests[device.DeviceKey] = now
	s.lastMu.Unlock()
	topic := "ring/" + device.LocationID + "/camera/" + device.DeviceKey + "/take_snapshot/command"
	if s.MQTTClient == nil || s.MQTTClient.Publish(topic, []byte("PRESS")) != nil {
		s.lastMu.Lock()
		if existed {
			s.lastRequests[device.DeviceKey] = prev
		} else {
			delete(s.lastRequests, device.DeviceKey)
		}
		s.lastMu.Unlock()
		resp.Skipped = append(resp.Skipped, &gen.SnapshotEntry{DeviceKey: device.DeviceKey, Label: label, Reason: "publish_failed"})
		return
	}
	dev.RememberSnapshot(device.DeviceKey, ctx)
	resp.Requested = append(resp.Requested, &gen.SnapshotEntry{DeviceKey: device.DeviceKey, Label: label})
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
		v := int32(*d.BatteryLevel)
		p.BatteryLevel = &v
	}
	if d.BatteryLife != nil {
		v := int32(*d.BatteryLife)
		p.BatteryLife = &v
	}
	if d.WirelessSignal != nil {
		v := int32(*d.WirelessSignal)
		p.WirelessSignal = &v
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
	if p.BatteryLevel != nil {
		v := int(*p.BatteryLevel)
		d.BatteryLevel = &v
	}
	if p.BatteryLife != nil {
		v := int(*p.BatteryLife)
		d.BatteryLife = &v
	}
	if p.WirelessSignal != nil {
		v := int(*p.WirelessSignal)
		d.WirelessSignal = &v
	}
	return d
}
