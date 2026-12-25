#!/usr/bin/env sh
set -eu

APP_DIR="${MAILGO_DIR:-$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)}"
RELEASE_URL="${MAILGO_RELEASE_URL:-https://github.com/z1HwanG/MailGo/releases/latest/download/mail-server-linux-amd64}"
HEALTH_URL="${MAILGO_HEALTH_URL:-http://127.0.0.1:18080/healthz}"
BINARY="$APP_DIR/mail-server-linux-amd64"
TMP="$(mktemp "$APP_DIR/.mail-server-linux-amd64.XXXXXX")"

cleanup() {
  rm -f "$TMP"
}
trap cleanup EXIT INT TERM

echo "Downloading latest verified main build from GitHub..."
curl -fL --retry 3 --retry-delay 2 --connect-timeout 15 -o "$TMP" "$RELEASE_URL"

if [ "$(od -An -tx1 -N4 "$TMP" | tr -d ' \n')" != "7f454c46" ]; then
  echo "Downloaded file is not a Linux ELF binary." >&2
  exit 1
fi

chmod 755 "$TMP"
mv "$TMP" "$BINARY"
trap - EXIT INT TERM

cd "$APP_DIR"
docker compose up -d --build

attempt=0
until curl -fsS --max-time 5 "$HEALTH_URL" >/dev/null; do
  attempt=$((attempt + 1))
  if [ "$attempt" -ge 20 ]; then
    echo "MailGO did not become healthy; recent logs:" >&2
    docker compose logs --tail=60 mail >&2
    exit 1
  fi
  sleep 2
done

echo "MailGO updated and healthy."
