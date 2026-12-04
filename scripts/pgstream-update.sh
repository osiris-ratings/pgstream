#!/usr/bin/env bash
# pgstream-update — Install or upgrade the Baselayer pgstream fork on a
# Debian/Ubuntu host.
#
# Fetches the .deb for this architecture from the osiris-ratings/pgstream
# GitHub release and installs it via apt. The package ships this script as
# /usr/bin/pgstream-update; on a host that does not have the package yet, run
# it straight from the repository:
#
#   curl -fsSL https://raw.githubusercontent.com/osiris-ratings/pgstream/baselayer/scripts/pgstream-update.sh | sudo bash
#
# The repository is public, so no token is needed. One is used when present
# ($PGSTREAM_RELEASE_TOKEN, or /etc/pgstream/release-token), which lifts the
# anonymous API rate limit and keeps working if the repository goes private.

set -euo pipefail

REPO="osiris-ratings/pgstream"
TOKEN_FILE="/etc/pgstream/release-token"
PACKAGED_BIN="/usr/bin/pgstream"
VERSION=""

usage() {
  cat >&2 <<'EOF'
Usage: pgstream-update [--version <tag>] [-h|--help]

Installs or upgrades pgstream from the osiris-ratings/pgstream GitHub release.

Options:
  --version <tag>   Install a specific tag (e.g. v1.6.0-baselayer.1).
                    Defaults to the latest release.
  -h, --help        Show this help.

Optional token (first match wins):
  1. $PGSTREAM_RELEASE_TOKEN environment variable
  2. /etc/pgstream/release-token (file, mode 0600)

A running pgstream keeps the binary it started with: restart whatever runs it
(on a shabti host, `sudo shabti-update` or `sudo systemctl restart shabtid`).
EOF
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --version)
      [[ $# -ge 2 ]] || { echo "error: --version requires a tag" >&2; exit 2; }
      VERSION="$2"
      shift 2
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      echo "error: unknown argument: $1" >&2
      usage
      exit 2
      ;;
  esac
done

if [[ "$(id -u)" -ne 0 ]]; then
  SUDO=sudo
else
  SUDO=
fi

if ! command -v dpkg >/dev/null 2>&1; then
  echo "error: dpkg not found: this script requires a Debian-based system." >&2
  exit 1
fi

missing=()
for cmd in curl jq; do
  command -v "$cmd" >/dev/null 2>&1 || missing+=("$cmd")
done
if [[ ${#missing[@]} -gt 0 ]]; then
  echo "Installing prerequisites: ${missing[*]} ca-certificates..."
  $SUDO apt-get update
  $SUDO apt-get install -y "${missing[@]}" ca-certificates
fi

TOKEN=""
if [[ -n "${PGSTREAM_RELEASE_TOKEN:-}" ]]; then
  TOKEN="$PGSTREAM_RELEASE_TOKEN"
elif [[ -r "$TOKEN_FILE" ]]; then
  TOKEN="$(cat "$TOKEN_FILE")"
fi
AUTH=()
if [[ -n "$TOKEN" ]]; then
  AUTH=(-H "Authorization: Bearer ${TOKEN}")
fi

ARCH="$(dpkg --print-architecture)"
case "$ARCH" in
  amd64|arm64) ;;
  *) echo "error: unsupported architecture: $ARCH" >&2; exit 1 ;;
esac

API="https://api.github.com/repos/${REPO}/releases"
if [[ -n "$VERSION" ]]; then
  REL_URL="${API}/tags/${VERSION}"
else
  REL_URL="${API}/latest"
fi

echo "Fetching release metadata from ${REL_URL#"${API}"/}..."
META="$(curl -fsSL \
  -H "Accept: application/vnd.github+json" \
  "${AUTH[@]}" \
  -H "X-GitHub-Api-Version: 2022-11-28" \
  "$REL_URL")"

TAG="$(printf '%s' "$META" | jq -r '.tag_name')"
ASSET="$(printf '%s' "$META" | jq -r --arg arch "$ARCH" '
  [.assets[] | select(.name | test("^pgstream_.*_" + $arch + "\\.deb$"))][0]
  | select(. != null) | "\(.id) \(.name)"
')"
if [[ -z "$ASSET" ]]; then
  echo "error: no .deb asset found for arch=${ARCH} in release ${TAG}." >&2
  exit 1
fi
ASSET_ID="${ASSET%% *}"
ASSET_NAME="${ASSET#* }"

WORKDIR="$(mktemp -d)"
trap 'rm -rf "$WORKDIR"' EXIT
# apt's sandbox user must be able to read the package.
chmod 755 "$WORKDIR"
DEB="${WORKDIR}/${ASSET_NAME}"

echo "Downloading ${ASSET_NAME} (${TAG})..."
curl -fsSL \
  -H "Accept: application/octet-stream" \
  "${AUTH[@]}" \
  -H "X-GitHub-Api-Version: 2022-11-28" \
  -o "$DEB" \
  "${API}/assets/${ASSET_ID}"

echo "Installing ${ASSET_NAME}..."
$SUDO apt-get install -y --allow-downgrades "$DEB"

# A pgstream copied by hand into a directory earlier on PATH would go on
# running in place of the package. Hand it over: keep the old file beside
# itself and leave a link to the packaged binary, so a supervisor that
# remembers the old path gets the new build too.
hash -r
RESOLVED="$(command -v pgstream || true)"
if [[ -n "$RESOLVED" && "$RESOLVED" != "$PACKAGED_BIN" && "$(readlink -f "$RESOLVED")" != "$PACKAGED_BIN" ]]; then
  BACKUP="${RESOLVED}.replaced-$(date +%Y%m%d%H%M%S)"
  echo "Found a pgstream outside the package at ${RESOLVED}, ahead of ${PACKAGED_BIN} on PATH."
  echo "  keeping it as ${BACKUP}"
  echo "  linking ${RESOLVED} -> ${PACKAGED_BIN}"
  $SUDO mv "$RESOLVED" "$BACKUP"
  $SUDO chmod a-x "$BACKUP"
  $SUDO ln -s "$PACKAGED_BIN" "$RESOLVED"
  hash -r
fi

WANT="${TAG#v}"
GOT="$(pgstream --version 2>/dev/null || true)"
if [[ "$GOT" != *"$WANT"* ]]; then
  echo "error: installed ${TAG}, but $(command -v pgstream || echo pgstream) reports: ${GOT:-nothing}" >&2
  exit 1
fi

echo "Installed: ${GOT} ($(command -v pgstream))"
echo "A running pgstream keeps its old binary until whatever runs it restarts."
