#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "$0")/.." && pwd)"
GO_BIN="${GO_BIN:-/tmp/opencode/event-processor-go}"
if [[ ! -x "$GO_BIN" ]]; then
  GO_BIN="$(mktemp)"
  (cd "$ROOT_DIR/go" && go build -o "$GO_BIN" ./cmd/event-processor)
fi
FAKE_CONFIG="${ROOT_DIR}/tests/fake_config_server.py"
PORT=50051

python3 "$FAKE_CONFIG" >/tmp/opencode/fake_config.log 2>&1 &
FAKE_PID=$!
GO_PID=""
cleanup() {
  if [[ -n "$GO_PID" ]]; then kill "$GO_PID" 2>/dev/null || true; fi
  kill "$FAKE_PID" 2>/dev/null || true
}
trap cleanup EXIT

env -i PATH="$PATH" HOME="${HOME:-/tmp}" \
  APP_NAME="event-processor-test" \
  DEVICE_NAME="test-device" \
  CONFIG_HOST="127.0.0.1" \
  CONFIG_HOST_PORT="8095" \
  MQTT_SERVER_ADDRESS="127.0.0.1" \
  RABBITMQ_SERVER_ADDRESS="127.0.0.1" \
  RING_DISCOVERY_TIMEOUT_SECONDS="0" \
  MESSAGE_EVENT_EXCHANGE_NAME="home_automation" \
  MESSAGE_CONTROL_EXPIRY_MS="60000" \
  "$GO_BIN" >/tmp/opencode/go_integration.log 2>&1 &
GO_PID=$!

for _ in $(seq 1 20); do
  if grpcurl -plaintext -import-path "$ROOT_DIR/go/internal/grpc/proto" -proto event_processor.proto 127.0.0.1:$PORT eventprocessor.EventProcessor/Ping >/tmp/opencode/ping.out 2>/tmp/opencode/ping.err; then
    break
  fi
  sleep 0.5
done

echo "PING:"
cat /tmp/opencode/ping.out
echo "GET DEVICES:"
grpcurl -plaintext -import-path "$ROOT_DIR/go/internal/grpc/proto" -proto event_processor.proto 127.0.0.1:$PORT eventprocessor.EventProcessor/GetDevices
echo "HEALTH:"
for path in /healthz /livez /readyz /api/running; do
  printf '%s -> ' "$path"
  curl -fsS "http://127.0.0.1:8085$path"
  echo
done
if [[ -x "$ROOT_DIR/.venv/bin/python" ]]; then
  echo "PYTHON GRPC CLIENT:"
  (cd "$ROOT_DIR" && EVENT_PROCESSOR_GRPC_HOST=127.0.0.1 EVENT_PROCESSOR_GRPC_PORT=$PORT .venv/bin/python -c '
from app.grpc_client import fetch_ring_devices_grpc, request_snapshot_grpc
print(fetch_ring_devices_grpc())
print(request_snapshot_grpc())
')
fi
echo "GO LOG (tail):"
tail -20 /tmp/opencode/go_integration.log
