#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "$0")/.." && pwd)"
GO_BIN="${GO_BIN:-/tmp/opencode/event-processor-go}"
FAKE_CONFIG="${ROOT_DIR}/tests/fake_config_server.py"
PORT=50051

if [[ ! -x "$GO_BIN" ]]; then
  echo "Go binary not found: $GO_BIN" >&2
  exit 1
fi

python3 "$FAKE_CONFIG" >/tmp/opencode/fake_config.log 2>&1 &
FAKE_PID=$!
cleanup() {
  kill "$FAKE_PID" 2>/dev/null || true
  if [[ -n "${GO_PID:-}" ]]; then kill "$GO_PID" 2>/dev/null || true; fi
}
trap cleanup EXIT

# shellcheck disable=SC1090
source /tmp/opencode/env.clean
export CONFIG_HOST=127.0.0.1 CONFIG_HOST_PORT=8095 MQTT_SERVER_ADDRESS=127.0.0.1 RABBITMQ_SERVER_ADDRESS=127.0.0.1 RING_DISCOVERY_TIMEOUT_SECONDS=0
"$GO_BIN" >/tmp/opencode/go_integration.log 2>&1 &
GO_PID=$!

for i in $(seq 1 20); do
  if grpcurl -plaintext -import-path "$ROOT_DIR/go/internal/grpc/proto" -proto event_processor.proto 127.0.0.1:$PORT eventprocessor.EventProcessor/Ping >/tmp/opencode/ping.out 2>/tmp/opencode/ping.err; then
    break
  fi
  sleep 1
done

echo "PING:"
cat /tmp/opencode/ping.out
grpcurl -plaintext -import-path "$ROOT_DIR/go/internal/grpc/proto" -proto event_processor.proto 127.0.0.1:$PORT eventprocessor.EventProcessor/GetDevices

echo "GO LOG (tail):"
tail -20 /tmp/opencode/go_integration.log
