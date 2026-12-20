#!/usr/bin/env bash
# Builds DVR Viewer for Mac, Windows and Linux and packages it as dist/DVR-Viewer-<version>.zip.
# Needs Go 1.24+ and zip. Cross-compiles from any OS; no Xcode needed.
set -euo pipefail
cd "$(dirname "$0")"

VERSION=${VERSION:-$(cat VERSION)-dev}
OUT="dist/DVR Viewer"
rm -rf dist
mkdir -p "$OUT"

build() { # GOOS GOARCH output-name
  echo "Building $3"
  CGO_ENABLED=0 GOOS=$1 GOARCH=$2 go build -trimpath -ldflags="-s -w -X github.com/dlfarl2/dvr-viewer/dvr.Version=$VERSION" -o "$OUT/$3" .
}
build darwin  arm64 dvrviewer-mac-arm64
build darwin  amd64 dvrviewer-mac-intel
build windows amd64 dvrviewer.exe
build linux   amd64 dvrviewer-linux
build linux   arm64 dvrviewer-linux-arm64

cp packaging/* "$OUT/"
cp dvr/web/jmuxer-LICENSE.txt dvr/web/leaflet-LICENSE.txt "$OUT/"
chmod +x "$OUT/Start DVR Viewer.command"

(cd dist && zip -qr -X "DVR-Viewer-$VERSION.zip" "DVR Viewer")
echo "Built dist/DVR-Viewer-$VERSION.zip"
