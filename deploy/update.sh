#!/usr/bin/env sh
set -eu

# MailGO versioned deployment / rollback script.
# Usage:
#   ./update.sh                 Deploy latest stable GitHub Release (skips -rc prereleases)
#   ./update.sh v0.0.1          Deploy a specific version tag
#   ./update.sh status          Show active release and downloaded local versions
#   MAILGO_AUTO_ROLLBACK=1 ./update.sh v0.0.2
#                               Also roll back automatically if health check fails after restart
#
# Host architecture is detected with `uname -m`: x86_64/amd64 -> amd64,
# aarch64/arm64 -> arm64. The matching release asset mail-server-linux-<arch>
# is verified from checksums.txt and cached under releases/<tag>/.
#
# The active path intentionally keeps the legacy filename
# mail-server-linux-amd64 for Dockerfile.runtime compatibility; its contents
# match the host architecture. The one-time releases/pre-tags snapshot also
# keeps the legacy filename mail-server-linux-amd64 on every host architecture.

SCRIPT_DIR="$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)"
SCRIPT_PATH="$SCRIPT_DIR/$(basename -- "$0")"
APP_DIR="${MAILGO_DIR:-$SCRIPT_DIR}"
REPO="${MAILGO_GITHUB_REPO:-z1HwanG/MailGo}"
HEALTH_URL="${MAILGO_HEALTH_URL:-http://127.0.0.1:18080/healthz}"
KEEP_RELEASES="${MAILGO_KEEP_RELEASES:-5}"
KEEP_CURRENT="${MAILGO_CURRENT_FILE:-$APP_DIR/current-release}"
RELEASES_DIR="$APP_DIR/releases"
LEGACY_ASSET="mail-server-linux-amd64"
# Legacy active filename expected by deploy/Dockerfile.runtime; contents are host-arch.
ACTIVE_LINK="$APP_DIR/$LEGACY_ASSET"
API_BASE="${MAILGO_GITHUB_API:-https://api.github.com/repos/$REPO}"

CURL_AUTH=""
if [ -n "${GITHUB_TOKEN:-}" ]; then
  CURL_AUTH="Authorization: Bearer ${GITHUB_TOKEN}"
fi

api_get() {
  if [ -n "$CURL_AUTH" ]; then
    curl -fsSL --retry 3 --retry-delay 2 --connect-timeout 15 -H "$CURL_AUTH" -H "Accept: application/vnd.github+json" "$1"
  else
    curl -fsSL --retry 3 --retry-delay 2 --connect-timeout 15 -H "Accept: application/vnd.github+json" "$1"
  fi
}

download() {
  url="$1"
  dest="$2"
  if [ -n "$CURL_AUTH" ]; then
    curl -fL --retry 3 --retry-delay 2 --connect-timeout 15 -H "$CURL_AUTH" -o "$dest" "$url"
  else
    curl -fL --retry 3 --retry-delay 2 --connect-timeout 15 -o "$dest" "$url"
  fi
}

resolve_latest_tag() {
  api_get "$API_BASE/releases/latest" | python3 -c 'import sys, json; print(json.load(sys.stdin)["tag_name"])'
}

detect_host_arch() {
  machine="$(uname -m)"
  case "$machine" in
    x86_64|amd64) printf '%s\n' amd64 ;;
    aarch64|arm64) printf '%s\n' arm64 ;;
    *)
      echo "Unsupported host architecture '$machine' (supported: x86_64/amd64 and aarch64/arm64)." >&2
      exit 1
      ;;
  esac
}

release_binary_for_tag() {
  tag="$1"
  if [ "$tag" = "pre-tags" ]; then
    printf '%s\n' "$RELEASES_DIR/pre-tags/$LEGACY_ASSET"
  else
    printf '%s\n' "$RELEASES_DIR/$tag/$RELEASE_ASSET"
  fi
}

verify_asset_checksum() {
  dir="$1"
  asset="$2"
  sumfile="$dir/checksums.txt"
  checksum_line="$(grep -E "(^|[[:space:]])\*?${asset}\$" "$sumfile" || true)"
  if [ -z "$checksum_line" ]; then
    echo "Missing checksum entry for $asset in $sumfile." >&2
    exit 1
  fi
  (
    cd "$dir"
    printf '%s\n' "$checksum_line" | sha256sum -c -
  )
}

read_current() {
  if [ -f "$KEEP_CURRENT" ]; then
    cat "$KEEP_CURRENT"
  elif [ -f "$APP_DIR/.active-release" ]; then
    cat "$APP_DIR/.active-release"
  else
    echo "(unmanaged binary at $ACTIVE_LINK)"
  fi
}

cmd_status() {
  echo "Active release: $(read_current)"
  if [ -d "$RELEASES_DIR" ]; then
    echo "Local releases:"
    ls -1 "$RELEASES_DIR" | sort -V | sed 's/^/  /'
  fi
  if [ -f "$ACTIVE_LINK" ]; then
    sha256sum "$ACTIVE_LINK"
  fi
}

if [ "${1:-}" = "status" ]; then
  cmd_status
  exit 0
fi

TARGET_TAG="${1:-}"
if [ -z "$TARGET_TAG" ]; then
  echo "Resolving latest stable release from GitHub ($REPO)..."
  TARGET_TAG="$(resolve_latest_tag)"
  echo "Latest stable tag: $TARGET_TAG"
fi

case "$TARGET_TAG" in
  v[0-9]*|pre-tags) ;;
  *)
    echo "Invalid version tag '$TARGET_TAG' (expected format like v0.0.1 or v0.0.1-rc.1, or 'pre-tags' for the pre-versioning snapshot)." >&2
    exit 1
    ;;
esac

HOST_ARCH="$(detect_host_arch)"
RELEASE_ASSET="mail-server-linux-$HOST_ARCH"
echo "Host architecture: $HOST_ARCH (release asset: $RELEASE_ASSET)"

mkdir -p "$RELEASES_DIR/$TARGET_TAG"
REL_DIR="$RELEASES_DIR/$TARGET_TAG"
REL_SUM="$REL_DIR/checksums.txt"
if [ "$TARGET_TAG" = "pre-tags" ]; then
  REL_ASSET_NAME="$LEGACY_ASSET"
else
  REL_ASSET_NAME="$RELEASE_ASSET"
fi
REL_BIN="$REL_DIR/$REL_ASSET_NAME"

PREV_TAG="$(read_current)"
if [ "$PREV_TAG" = "(unmanaged binary at $ACTIVE_LINK)" ] && [ -f "$ACTIVE_LINK" ]; then
  # Preserve the pre-versioning binary once so rollback works even before the first tagged deploy.
  mkdir -p "$RELEASES_DIR/pre-tags"
  if [ ! -f "$RELEASES_DIR/pre-tags/$LEGACY_ASSET" ]; then
    cp "$ACTIVE_LINK" "$RELEASES_DIR/pre-tags/$LEGACY_ASSET"
  fi
  if [ ! -f "$RELEASES_DIR/pre-tags/checksums.txt" ]; then
    (
      cd "$RELEASES_DIR/pre-tags"
      sha256sum "$LEGACY_ASSET" > checksums.txt
    )
  fi
fi

# Backfill checksums for pre-tags snapshots created by older script versions.
if [ "$TARGET_TAG" = "pre-tags" ] && [ -f "$REL_BIN" ] && [ ! -f "$REL_SUM" ]; then
  (
    cd "$REL_DIR"
    sha256sum "$LEGACY_ASSET" > checksums.txt
  )
fi

if [ ! -f "$REL_BIN" ] || [ ! -f "$REL_SUM" ]; then
  if [ "$TARGET_TAG" = "pre-tags" ]; then
    echo "No pre-tags snapshot binary found at $REL_BIN." >&2
    exit 1
  fi
  TMP_DIR="$(mktemp -d "$APP_DIR/.dl-$TARGET_TAG.XXXXXX")"
  trap 'rm -rf "$TMP_DIR"' EXIT INT TERM
  BASE_URL="https://github.com/$REPO/releases/download/$TARGET_TAG"
  echo "Downloading $TARGET_TAG asset $RELEASE_ASSET..."
  download "$BASE_URL/$RELEASE_ASSET" "$TMP_DIR/$RELEASE_ASSET"
  download "$BASE_URL/checksums.txt" "$TMP_DIR/checksums.txt"
  verify_asset_checksum "$TMP_DIR" "$RELEASE_ASSET"
  if [ "$(od -An -tx1 -N4 "$TMP_DIR/$RELEASE_ASSET" | tr -d ' \n')" != "7f454c46" ]; then
    echo "Downloaded file is not a Linux ELF binary." >&2
    exit 1
  fi
  chmod 755 "$TMP_DIR/$RELEASE_ASSET"
  cp "$TMP_DIR/$RELEASE_ASSET" "$REL_BIN"
  cp "$TMP_DIR/checksums.txt" "$REL_SUM"
  rm -rf "$TMP_DIR"
  trap - EXIT INT TERM
else
  echo "Using cached binary in $REL_DIR (verifying SHA-256)..."
  verify_asset_checksum "$REL_DIR" "$REL_ASSET_NAME"
fi

echo "Switching MailGO: $PREV_TAG -> $TARGET_TAG"
cp "$REL_BIN" "$ACTIVE_LINK.tmp"
chmod 755 "$ACTIVE_LINK.tmp"
mv -f "$ACTIVE_LINK.tmp" "$ACTIVE_LINK"

cd "$APP_DIR"
docker compose up -d --build

attempt=0
healthy=0
while [ "$attempt" -lt 25 ]; do
  if curl -fsS --max-time 5 "$HEALTH_URL" >/dev/null 2>&1; then
    healthy=1
    break
  fi
  attempt=$((attempt + 1))
  if [ "$attempt" -lt 25 ]; then
    sleep 2
  fi
done

if [ "$healthy" -ne 1 ]; then
  echo "ERROR: MailGO did not become healthy after deploying $TARGET_TAG. Recent logs:" >&2
  docker compose logs --tail=80 mail >&2
  can_rollback=0
  case "$PREV_TAG" in
    v[0-9]*|pre-tags)
      if [ "$PREV_TAG" != "$TARGET_TAG" ] && [ -f "$(release_binary_for_tag "$PREV_TAG")" ]; then
        can_rollback=1
      fi
      ;;
  esac
  if [ "${MAILGO_AUTO_ROLLBACK:-0}" = "1" ]; then
    if [ "$can_rollback" -eq 1 ]; then
      echo "MAILGO_AUTO_ROLLBACK=1 set: rolling back to $PREV_TAG" >&2
      export MAILGO_AUTO_ROLLBACK=0
      exec "$SCRIPT_PATH" "$PREV_TAG"
    else
      echo "Cannot auto-rollback: previous release '$PREV_TAG' is not available in releases/." >&2
    fi
  else
    echo "To roll back manually run: $0 $PREV_TAG" >&2
    if [ -d "$RELEASES_DIR/pre-tags" ] && [ "$PREV_TAG" = "(unmanaged binary at $ACTIVE_LINK)" ]; then
      echo "Pre-tag snapshot binary saved at: $RELEASES_DIR/pre-tags/$LEGACY_ASSET" >&2
    fi
  fi
  exit 1
fi

echo "$TARGET_TAG" > "$KEEP_CURRENT"

# Prune old release directories beyond KEEP_RELEASES (never remove the active or just-deployed one).
if [ "$KEEP_RELEASES" -gt 0 ] && [ -d "$RELEASES_DIR" ]; then
  ls -1 "$RELEASES_DIR" | grep '^v' | sort -Vr | tail -n "+$((KEEP_RELEASES + 1))" | while IFS= read -r old; do
    if [ "$old" != "$TARGET_TAG" ] && [ "$old" != "$PREV_TAG" ] && [ -n "$old" ]; then
      echo "Pruning old release: $old"
      rm -rf "$RELEASES_DIR/$old"
    fi
  done
fi

echo "MailGO $TARGET_TAG is deployed and healthy ($HEALTH_URL)."
