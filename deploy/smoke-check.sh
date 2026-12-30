#!/usr/bin/env sh
set -eu

# Post-deploy smoke check for MailGO on the production host (does NOT change any state).
SCRIPT_DIR="$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)"
APP_DIR="${MAILGO_DIR:-$SCRIPT_DIR}"
HEALTH_URL="${MAILGO_HEALTH_URL:-http://127.0.0.1:18080/healthz}"
SMTP_PORT="${MAILGO_SMTP_PORT:-25}"
IMAPS_PORT="${MAILGO_IMAPS_PORT:-993}"

echo "1/4 Checking HTTP health endpoint ($HEALTH_URL)..."
body="$(curl -fsS --max-time 5 "$HEALTH_URL")"
if [ "$body" != "ok" ]; then
  echo "FAIL: unexpected health body: $body" >&2
  exit 1
fi
echo "OK: /healthz returned ok"

echo "2/4 Checking container state..."
status="$(docker inspect -f '{{.State.Status}}' mailgo)"
if [ "$status" != "running" ]; then
  echo "FAIL: container mailgo state is $status" >&2
  exit 1
fi
if docker compose -f "$APP_DIR/docker-compose.yml" logs --since=5m mail 2>&1 | grep -q 'panic:'; then
  echo "FAIL: found panic: in recent container logs" >&2
  docker compose -f "$APP_DIR/docker-compose.yml" logs --since=5m --tail=40 mail >&2
  exit 1
fi
echo "OK: container running, no Go panic in last 5 minutes"

echo "3/4 Checking SMTP ($SMTP_PORT) banner and IMAPS ($IMAPS_PORT) TCP reachability..."
python3 - "$SMTP_PORT" "$IMAPS_PORT" <<'PY'
import socket, sys
smtp_port, imaps_port = int(sys.argv[1]), int(sys.argv[2])
with socket.create_connection(("127.0.0.1", smtp_port), timeout=5) as s:
    banner = s.recv(128).decode("utf-8", "replace").strip()
    if not banner.startswith("220"):
        raise SystemExit(f"Unexpected SMTP banner: {banner!r}")
    print("SMTP banner:", banner)
with socket.create_connection(("127.0.0.1", imaps_port), timeout=5):
    print(f"IMAPS 127.0.0.1:{imaps_port} TCP connect OK")
PY

echo "4/4 Summary"
echo "Active release: $(cat "$APP_DIR/current-release" 2>/dev/null || echo unknown)"
docker ps --filter name=mailgo --format 'table {{.Names}}\t{{.Status}}\t{{.Ports}}'
echo "Smoke check passed. Remember to also send one real test email (inbound + outbound) for protocol-level verification."
