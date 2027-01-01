from app.grpc_client import device_snapshot_to_dict, snapshot_entry_to_dict
from app.grpc_gen import event_processor_pb2 as pb2


def test_device_snapshot_maps_all_fields_and_optional_presence():
    snapshot = pb2.DeviceSnapshot(
        device_key="cam-1",
        component="camera",
        location_id="loc-1",
        label="Front Gate",
        model="Ring Doorbell",
        availability="online",
        battery_level=0,
        battery_status="low",
        wireless_signal=-67,
        wireless_network="wifi",
        tamper_status="ok",
        comm_status="ok",
        link_quality="ok",
        firmware_status="up-to-date",
        device_reported_at="2026-11-28T05:00:00Z",
        last_seen="2026-11-28T05:00:00Z",
        states={"motion": "ON"},
    )
    result = device_snapshot_to_dict(snapshot)
    assert result["deviceKey"] == "cam-1"
    assert result["component"] == "camera"
    assert result["locationId"] == "loc-1"
    assert result["label"] == "Front Gate"
    assert result["model"] == "Ring Doorbell"
    assert result["availability"] == "online"
    assert result["batteryLevel"] == 0
    assert result["batteryLife"] is None
    assert result["batteryStatus"] == "low"
    assert result["wirelessSignal"] == -67
    assert result["wirelessNetwork"] == "wifi"
    assert result["tamperStatus"] == "ok"
    assert result["commStatus"] == "ok"
    assert result["linkQuality"] == "ok"
    assert result["firmwareStatus"] == "up-to-date"
    assert result["deviceReportedAt"] == "2026-11-28T05:00:00Z"
    assert result["lastSeen"] == "2026-11-28T05:00:00Z"
    assert result["states"] == {"motion": "ON"}


def test_snapshot_entry_omits_unset_optional_reason_and_retry():
    requested = snapshot_entry_to_dict(pb2.SnapshotEntry(device_key="cam-1", label="Front Gate"))
    assert requested == {"device_key": "cam-1", "label": "Front Gate"}
    skipped = snapshot_entry_to_dict(
        pb2.SnapshotEntry(
            device_key="cam-2",
            label="Patio",
            reason="recently_requested",
            retry_after_seconds=7,
        )
    )
    assert skipped == {
        "device_key": "cam-2",
        "label": "Patio",
        "reason": "recently_requested",
        "retry_after_seconds": 7,
    }


def test_metadata_from_headers_lowercases_keys():
    from app.grpc_client import metadata_from_headers

    assert metadata_from_headers(None) == ()
    assert metadata_from_headers({"Traceparent": "tp", "baggage": "b"}) == (
        ("traceparent", "tp"),
        ("baggage", "b"),
    )
