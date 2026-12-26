#!/usr/bin/env sh
set -eu

REPO="tangchengxiang666/DocSync"
VERSION="${DOCSYNC_VERSION:-latest}"
INSTALL_DIR="${DOCSYNC_INSTALL_DIR:-}"

OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
case "$OS" in
  linux) OS="linux" ;;
  darwin) OS="darwin" ;;
  *)
    echo "Unsupported OS: $OS (use install.ps1 on Windows)" >&2
    exit 1
    ;;
esac

ARCH="$(uname -m)"
case "$ARCH" in
  x86_64|amd64) ARCH="amd64" ;;
  arm64|aarch64) ARCH="arm64" ;;
  *)
    echo "Unsupported architecture: $ARCH" >&2
    exit 1
    ;;
esac

if [ "$VERSION" = "latest" ]; then
  VERSION="$(curl -fsSL "https://api.github.com/repos/${REPO}/releases/latest" | sed -n 's/.*"tag_name": *"\([^"]*\)".*/\1/p' | head -n 1)"
  if [ -z "$VERSION" ]; then
    echo "Failed to resolve latest release tag from GitHub." >&2
    exit 1
  fi
fi

case "$VERSION" in
  ""|*[!a-zA-Z0-9._+-]*) echo "Invalid release version" >&2; exit 1 ;;
esac
ARCHIVE="docsync_${VERSION}_${OS}_${ARCH}.tar.gz"
BASE_URL="https://github.com/${REPO}/releases/download/${VERSION}"

TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT

echo "Downloading DocSync ${VERSION} (${OS}/${ARCH})..."
curl -fsSL "${BASE_URL}/${ARCHIVE}" -o "${TMP_DIR}/${ARCHIVE}"
curl -fsSL "${BASE_URL}/checksums.txt" -o "${TMP_DIR}/checksums.txt"

EXPECTED="$(awk -v file="$ARCHIVE" '{sub(/\r$/, "")} NF == 2 && ($2 == file || $2 == "*" file) {print tolower($1)}' "$TMP_DIR/checksums.txt")"
if command -v sha256sum >/dev/null 2>&1; then
  ACTUAL="$(sha256sum < "$TMP_DIR/$ARCHIVE")"
elif command -v shasum >/dev/null 2>&1; then
  ACTUAL="$(shasum -a 256 < "$TMP_DIR/$ARCHIVE")"
else
  echo "SHA-256 verification requires sha256sum or shasum" >&2
  exit 1
fi
if [ "${#EXPECTED}" -ne 64 ] || [ "${ACTUAL%% *}" != "$EXPECTED" ]; then
  echo "Missing, ambiguous or incorrect checksum for $ARCHIVE" >&2
  exit 1
fi

tar -xzf "${TMP_DIR}/${ARCHIVE}" -C "${TMP_DIR}"

if [ -z "$INSTALL_DIR" ]; then
  if [ -w "/usr/local/bin" ]; then
    INSTALL_DIR="/usr/local/bin"
  else
    INSTALL_DIR="${HOME}/.local/bin"
  fi
fi

mkdir -p "$INSTALL_DIR"
install -m 0755 "${TMP_DIR}/docsync" "${INSTALL_DIR}/docsync"

echo "Installed docsync ${VERSION} to ${INSTALL_DIR}/docsync"
case ":$PATH:" in
  *":${INSTALL_DIR}:"*) ;;
  *)
    echo "Note: add ${INSTALL_DIR} to your PATH:"
    echo "  export PATH=\"${INSTALL_DIR}:\$PATH\""
    ;;
esac
