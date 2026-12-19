#!/usr/bin/env sh
set -eu
DIR=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
OS=$(uname -s | tr '[:upper:]' '[:lower:]')
ARCH=$(uname -m)
case "$ARCH" in
  x86_64|amd64) ARCH=amd64 ;;
  aarch64|arm64) ARCH=arm64 ;;
  *) ARCH=unknown ;;
esac

# Prefer an executable built for this exact operating system and CPU.
BIN="$DIR/bin/$OS-$ARCH/nguiland"
if [ -x "$BIN" ]; then
  exec "$BIN" "$@"
fi

# No matching prebuilt binary: build natively when Go is available.
if command -v go >/dev/null 2>&1; then
  (cd "$DIR" && go build -o nguiland ./cmd/nguiland)
  exec "$DIR/nguiland" "$@"
fi

echo "No prebuilt binary for $OS-$ARCH and Go is not installed." >&2
echo "Use a distribution containing a prebuilt binary, or install Go 1.26+ and run make build-all." >&2
exit 1
