"""gRPC client helpers for talking to the Go event processor."""

import os
from typing import Any

import grpc

from app.grpc_gen import event_processor_pb2 as pb2
from app.grpc_gen import event_processor_pb2_grpc as pb2_grpc


def channel():
    host = os.environ.get("EVENT_PROCESSOR_GRPC_HOST", "localhost")
    port = os.environ.get("EVENT_PROCESSOR_GRPC_PORT", "50051")
    return grpc.insecure_channel(f"{host}:{port}")


def fetch_ring_devices_grpc() -> list[dict[str, Any]]:
    with channel() as ch:
        stub = pb2_grpc.EventProcessorStub(ch)
        resp = stub.GetDevices(pb2.GetDevicesRequest(), timeout=5)
        return [
            {
                "deviceKey": d.device_key,
                "component": d.component,
                "locationId": d.location_id,
                "label": d.label,
                "model": d.model,
                "availability": d.availability,
                "batteryLevel": d.battery_level if d.battery_level else None,
                "states": dict(d.states),
            }
            for d in resp.devices
        ]


def request_snapshot_grpc(device_key=None, camera_keys=None) -> dict[str, Any]:
    with channel() as ch:
        stub = pb2_grpc.EventProcessorStub(ch)
        req = pb2.RequestSnapshotRequest(device_key=device_key or "", camera_keys=camera_keys or [])
        resp = stub.RequestSnapshot(req, timeout=5)
        return {
            "requested": [{"device_key": r.device_key, "label": r.label} for r in resp.requested],
            "skipped": [{"device_key": s.device_key, "label": s.label, "reason": s.reason} for s in resp.skipped],
        }


def invalidate_config_grpc(device_key) -> None:
    with channel() as ch:
        stub = pb2_grpc.EventProcessorStub(ch)
        stub.InvalidateConfig(pb2.InvalidateConfigRequest(device_key=device_key), timeout=5)
