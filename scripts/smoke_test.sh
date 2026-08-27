#!/usr/bin/env bash
# Smoke test for the edge telemetry router.
#
# It builds the binary, starts the server on a temporary database, waits for
# the health check to succeed, posts a temperature alert frame (generated with
# the framegen helper so the CRC is correct), verifies the duplicate returns
# 409, then checks events and device state. A trap kills the server and removes
# temporary data on exit.
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

PORT="${TELEMETRY_SMOKE_PORT:-18080}"
TMP_DIR="$(mktemp -d)"
export TELEMETRY_DB_PATH="$TMP_DIR/telemetry.db"
export TELEMETRY_STREAM_DIR="$TMP_DIR/streams"
export TELEMETRY_PORT="$PORT"

SERVER_PID=""
cleanup() {
  if [[ -n "$SERVER_PID" ]] && kill -0 "$SERVER_PID" 2>/dev/null; then
    kill "$SERVER_PID" 2>/dev/null || true
    wait "$SERVER_PID" 2>/dev/null || true
  fi
  rm -rf "$TMP_DIR"
}
trap cleanup EXIT

echo "==> building server binary"
BIN="$TMP_DIR/edgetelemetry"
go build -o "$BIN" ./cmd/edgetelemetry

echo "==> starting server on :$PORT"
"$BIN" &
SERVER_PID=$!

echo "==> waiting for health check"
HEALTH_OK=""
for _ in $(seq 1 60); do
  if curl -sf "http://127.0.0.1:$PORT/healthz" >/dev/null 2>&1; then
    HEALTH_OK="1"
    break
  fi
  sleep 0.25
done
if [[ -z "$HEALTH_OK" ]]; then
  echo "health check did not succeed" >&2
  exit 1
fi
echo "    healthz OK"

echo "==> generating temperature alert frame"
FRAME_JSON="$(go run ./cmd/framegen -id smoke-dev-001 -fields temperature=95)"

echo "==> posting ingest frame (expect 202)"
INGEST_CODE="$(curl -s -o "$TMP_DIR/ingest_resp.json" -w '%{http_code}' \
  -X POST -H 'Content-Type: application/json' \
  --data-binary "$FRAME_JSON" "http://127.0.0.1:$PORT/api/v1/ingest")"
if [[ "$INGEST_CODE" != "202" ]]; then
  echo "expected 202, got $INGEST_CODE" >&2
  cat "$TMP_DIR/ingest_resp.json" >&2
  exit 1
fi
echo "    ingest 202"

echo "==> duplicate frame (expect 409)"
DUP_CODE="$(curl -s -o /dev/null -w '%{http_code}' \
  -X POST -H 'Content-Type: application/json' \
  --data-binary "$FRAME_JSON" "http://127.0.0.1:$PORT/api/v1/ingest")"
if [[ "$DUP_CODE" != "409" ]]; then
  echo "expected 409, got $DUP_CODE" >&2
  exit 1
fi
echo "    duplicate 409"

echo "==> query events (expect at least one)"
EVENTS_JSON="$(curl -sf "http://127.0.0.1:$PORT/api/v1/events?device_id=smoke-dev-001")"
if ! echo "$EVENTS_JSON" | grep -q '"total":[1-9]'; then
  echo "expected at least one event, got: $EVENTS_JSON" >&2
  exit 1
fi
echo "    events found"

echo "==> query device state (expect warning)"
DEVICE_JSON="$(curl -sf "http://127.0.0.1:$PORT/api/v1/devices/smoke-dev-001")"
if ! echo "$DEVICE_JSON" | grep -q '"state":"warning"'; then
  echo "expected state warning, got: $DEVICE_JSON" >&2
  exit 1
fi
echo "    device state warning"

echo "==> verifying SQLite persistence artefacts"
if [[ ! -f "$TELEMETRY_DB_PATH" ]]; then
  echo "database file missing" >&2
  exit 1
fi
if [[ ! -f "$TELEMETRY_STREAM_DIR/critical.log" ]]; then
  # A warning event routes to stdout, not the critical file; critical file is
  # only written when a critical event is produced. Accept either a critical
  # log or the stdout routing having been exercised via events.
  echo "    (no critical.log as expected for warning-only alert)"
fi

echo "SMOKE TEST PASSED"
