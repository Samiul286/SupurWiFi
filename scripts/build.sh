#!/bin/bash
# Build SuperWiFi release artifacts for all supported architectures
# (armv7, arm64, x86_64) in the shipped release layout (PRD §3.1).
set -euo pipefail
cd "$(dirname "$0")/.."

VERSION="$(grep -o 'v2026[0-9.]*' internal/version/version.go | head -1)"
OUT="dist"
rm -rf "$OUT"
mkdir -p "$OUT"

build() {
  local arch="$1" goarch="$2" goarm="${3:-}"
  echo "==> building linux/$arch"
  local stage="build/$arch/superwifi"
  rm -rf "build/$arch"
  mkdir -p "$stage/bin" "$stage/files"
  CGO_ENABLED=0 GOOS=linux GOARCH="$goarch" GOARM="$goarm" \
    go build -trimpath -ldflags="-s -w" -o "$stage/bin/superwifid" .
  (cd "$stage/bin" && ln -s superwifid sw)
  cp files/* "$stage/files/"
  cp -r portal "$stage/portal"
  printf '%s\n' "$VERSION" > "$stage/VERSION"
  tar -C "build/$arch" -czf "$OUT/superwifi-linux-$arch.tar.gz" superwifi
  rm -rf "build/$arch"
}

build x86_64 amd64
build arm64 arm64
build armv7 arm 7

(
  cd "$OUT"
  : > SHA256SUMS
  for f in superwifi-linux-*.tar.gz; do
    sha256sum "$f" >> SHA256SUMS
  done
)
cp install.sh "$OUT/" 2>/dev/null || true

echo
echo "Release $VERSION:"
ls -la "$OUT"
