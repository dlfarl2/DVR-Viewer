#!/bin/bash
# Builds "DVR Viewer.app" (Apple Silicon + Intel in one app) and a DMG to install it.
# Runs on a Mac with Go and the Xcode command line tools (GitHub Actions uses this).
# Usage: desktop/build/build-mac.sh [build number]
set -euo pipefail
cd "$(dirname "$0")/.."            # desktop/
BUILD=${1:-0}
# VERSION: the full version, e.g. 0.1.0-beta.1 (default: the VERSION file + "-dev.<build>").
VERSION=${VERSION:-$(cat ../VERSION)-dev.$BUILD}
VFLAG="-X github.com/dlfarl2/dvr-viewer/dvr.Version=$VERSION"
NUMVER=${VERSION%%-*}                 # 0.1.0
PKGVER=${VERSION/-/\~}                 # 0.1.0~beta.1: sorts before 0.1.0 in apt and rpm
COMMIT=$(git rev-parse --short HEAD 2>/dev/null || echo dev)
OUT=dist
APP="$OUT/DVR Viewer.app"
rm -rf "$OUT" && mkdir -p "$APP/Contents/MacOS" "$APP/Contents/Resources"

go mod tidy
export CGO_ENABLED=1
export CGO_CFLAGS="-mmacosx-version-min=11.0"
export CGO_LDFLAGS="-framework UniformTypeIdentifiers -mmacosx-version-min=11.0"
for arch in arm64 amd64; do
  echo "Building ${arch}..."
  GOOS=darwin GOARCH=$arch go build -tags desktop,production -trimpath \
    -ldflags "-s -w $VFLAG -X 'main.buildID=build $BUILD, $COMMIT'" -o "$OUT/dvrviewer-$arch" .
done
lipo -create -output "$APP/Contents/MacOS/DVR Viewer" "$OUT/dvrviewer-arm64" "$OUT/dvrviewer-amd64"
rm "$OUT"/dvrviewer-*
../release/notices.sh desktop darwin desktop,production > "$OUT/THIRD-PARTY-NOTICES.txt"
cp "$OUT/THIRD-PARTY-NOTICES.txt" "$APP/Contents/Resources/"

sed -e "s/@VERSION@/$NUMVER/" -e "s/@BUILD@/$BUILD/" build/darwin/Info.plist > "$APP/Contents/Info.plist"

# App icon from the 1024px PNG.
ICONSET="$OUT/AppIcon.iconset"; mkdir -p "$ICONSET"
for s in 16 32 128 256 512; do
  sips -z $s $s build/appicon.png --out "$ICONSET/icon_${s}x${s}.png" >/dev/null
  sips -z $((s*2)) $((s*2)) build/appicon.png --out "$ICONSET/icon_${s}x${s}@2x.png" >/dev/null
done
iconutil -c icns -o "$APP/Contents/Resources/AppIcon.icns" "$ICONSET"
rm -rf "$ICONSET"

# Not signed with an Apple Developer ID: an ad-hoc signature lets it run on Apple Silicon.
codesign --force --deep --sign - "$APP"
codesign --verify --verbose "$APP"

# DMG with the app and a shortcut to Applications to drag it onto.
STAGE="$OUT/dmg"; mkdir -p "$STAGE"
cp -R "$APP" "$STAGE/"
cp "build/darwin/Read Me.txt" "$OUT/THIRD-PARTY-NOTICES.txt" "$STAGE/"
ln -s /Applications "$STAGE/Applications"
DMG="$OUT/DVR-Viewer-$VERSION-mac.dmg"
hdiutil create -volname "DVR Viewer" -srcfolder "$STAGE" -ov -format UDZO "$DMG"
rm -rf "$STAGE"
echo "Built $DMG"
