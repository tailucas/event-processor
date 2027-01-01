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


def metadata_from_headers(headers: dict[str, str] | None) -> tuple[tuple[str, str], ...]:
    """Convert an HTTP-style W3C carrier to gRPC metadata."""
    if not headers:
        return ()
    return tuple((str(key).lower(), str(value)) for key, value in headers.items())


def device_snapshot_to_dict(snapshot: Any) -> dict[str, Any]:
    """Convert a protobuf DeviceSnapshot to the JSON shape of GET /devices."""
    return {
        "deviceKey": snapshot.device_key,
        "component": snapshot.component,
        "locationId": snapshot.location_id,
        "label": snapshot.label,
        "model": snapshot.model,
        "availability": snapshot.availability,
        "batteryLevel": snapshot.battery_level if snapshot.HasField("battery_level") else None,
        "batteryLife": snapshot.battery_life if snapshot.HasField("battery_life") else None,
        "batteryStatus": snapshot.battery_status,
        "wirelessSignal": snapshot.wireless_signal if snapshot.HasField("wireless_signal") else None,
        "wirelessNetwork": snapshot.wireless_network,
        "tamperStatus": snapshot.tamper_status,
        "commStatus": snapshot.comm_status,
        "linkQuality": snapshot.link_quality,
        "firmwareStatus": snapshot.firmware_status,
        "deviceReportedAt": snapshot.device_reported_at,
        "lastSeen": snapshot.last_seen,
        "states": dict(snapshot.states),
    }


def snapshot_entry_to_dict(entry: Any) -> dict[str, Any]:
    result: dict[str, Any] = {
        "device_key": entry.device_key,
        "label": entry.label,
    }
    if entry.reason:
        result["reason"] = entry.reason
    if entry.HasField("retry_after_seconds"):
        result["retry_after_seconds"] = entry.retry_after_seconds
    return result


def fetch_ring_devices_grpc(headers: dict[str, str] | None = None) -> list[dict[str, Any]]:
    with channel() as ch:
        stub = pb2_grpc.EventProcessorStub(ch)
        resp = stub.GetDevices(
            pb2.GetDevicesRequest(),
            metadata=metadata_from_headers(headers),
            timeout=5,
        )
        return [device_snapshot_to_dict(d) for d in resp.devices]


def request_snapshot_grpc(
    device_key=None, camera_keys=None, headers: dict[str, str] | None = None
) -> dict[str, Any]:
    with channel() as ch:
        stub = pb2_grpc.EventProcessorStub(ch)
        req = pb2.RequestSnapshotRequest(device_key=device_key or "", camera_keys=camera_keys or [])
        resp = stub.RequestSnapshot(
            req,
            metadata=metadata_from_headers(headers),
            timeout=5,
        )
        return {
            "requested": [snapshot_entry_to_dict(r) for r in resp.requested],
            "skipped": [snapshot_entry_to_dict(s) for s in resp.skipped],
        }


def invalidate_config_grpc(device_key, headers: dict[str, str] | None = None) -> None:
    with channel() as ch:
        stub = pb2_grpc.EventProcessorStub(ch)
        stub.InvalidateConfig(
            pb2.InvalidateConfigRequest(device_key=device_key),
            metadata=metadata_from_headers(headers),
            timeout=5,
        )
