#!/bin/bash
# Builds DVRViewer.exe and its installer for 64-bit Windows. Runs on Linux (GitHub
# Actions) or a Mac: Windows builds need no C compiler.
# Needs: Go, go-winres (go install github.com/tc-hib/go-winres@latest), NSIS (makensis).
# Usage: desktop/build/build-windows.sh [build number]
set -euo pipefail
cd "$(dirname "$0")/.."            # desktop/
BUILD=${1:-0}
# VERSION: the full version, e.g. 0.1.0-beta.1 (default: the VERSION file + "-dev.<build>").
VERSION=${VERSION:-$(cat ../VERSION)-dev.$BUILD}
VFLAG="-X github.com/dlfarl2/dvr-viewer/dvr.Version=$VERSION"
NUMVER=${VERSION%%-*}                 # 0.1.0
PKGVER=${VERSION/-/\~}                 # 0.1.0~beta.1: sorts before 0.1.0 in apt and rpm
COMMIT=$(git rev-parse --short HEAD 2>/dev/null || echo dev)
OUT=dist/windows
rm -rf "$OUT" && mkdir -p "$OUT"

go mod tidy

# Icon, version information and manifest (as an ordinary user; DPI aware) for the .exe.
go-winres simply --arch amd64 --icon build/windows/icon.ico --manifest gui \
  --product-name "DVR Viewer" --file-description "DVR Viewer" \
  --product-version "$NUMVER.$BUILD" --file-version "$NUMVER.$BUILD" \
  --original-filename DVRViewer.exe --copyright "DVR Viewer"

GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -tags desktop,production -trimpath \
  -ldflags "-s -w -H windowsgui $VFLAG -X 'main.buildID=build $BUILD, $COMMIT'" -o "$OUT/DVRViewer.exe" .
rm -f rsrc_windows_*.syso
GOARCH=amd64 ../release/notices.sh desktop windows desktop,production > "$OUT/THIRD-PARTY-NOTICES.txt"

INSTALLER="DVR-Viewer-$VERSION-windows-setup.exe"
makensis -V2 -DVERSION="$VERSION" -DNUMVER="$NUMVER" -DBUILD="$BUILD" -DEXE="$PWD/$OUT/DVRViewer.exe" -DNOTICES="$PWD/$OUT/THIRD-PARTY-NOTICES.txt" \
  -DOUTFILE="$PWD/$OUT/$INSTALLER" build/windows/installer.nsi
echo "Built $OUT/$INSTALLER"
