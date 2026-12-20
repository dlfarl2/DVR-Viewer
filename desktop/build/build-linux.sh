#!/bin/bash
# Builds DVR Viewer for Linux as .deb (Ubuntu, Debian, Mint...) and .rpm (Fedora...)
# packages for this machine's architecture (amd64 or arm64).
# Needs: Go, a C compiler, libgtk-3-dev, libwebkit2gtk-4.1-dev, dpkg-deb, rpmbuild.
# Build on an older distribution (Ubuntu 22.04) so the program runs on newer ones too.
# Usage: desktop/build/build-linux.sh [build number]
set -euo pipefail
cd "$(dirname "$0")/.."            # desktop/
BUILD=${1:-0}
# VERSION: the full version, e.g. 0.1.0-beta.1 (default: the VERSION file + "-dev.<build>").
VERSION=${VERSION:-$(cat ../VERSION)-dev.$BUILD}
VFLAG="-X github.com/dlfarl2/dvr-viewer/dvr.Version=$VERSION"
NUMVER=${VERSION%%-*}                 # 0.1.0
PKGVER=${VERSION/-/\~}                 # 0.1.0~beta.1: sorts before 0.1.0 in apt and rpm
COMMIT=$(git rev-parse --short HEAD 2>/dev/null || echo dev)
case "$(uname -m)" in
  x86_64) DEBARCH=amd64; RPMARCH=x86_64 ;;
  aarch64|arm64) DEBARCH=arm64; RPMARCH=aarch64 ;;
  *) echo "unsupported architecture $(uname -m)"; exit 1 ;;
esac
OUT=dist/linux
ROOT="$OUT/root"
rm -rf "$OUT" && mkdir -p "$ROOT"

[ -n "${SKIP_TIDY:-}" ] || go mod tidy
CGO_ENABLED=1 go build -tags desktop,production,webkit2_41 -trimpath \
  -ldflags "-s -w $VFLAG -X 'main.buildID=build $BUILD, $COMMIT'" -o "$OUT/dvr-viewer" .

install -Dm755 "$OUT/dvr-viewer" "$ROOT/usr/bin/dvr-viewer"
install -Dm644 build/linux/dvr-viewer.desktop "$ROOT/usr/share/applications/dvr-viewer.desktop"
install -Dm644 build/linux/com.dlfarl2.dvrviewer.policy "$ROOT/usr/share/polkit-1/actions/com.dlfarl2.dvrviewer.policy"
install -Dm644 build/linux/README.txt "$ROOT/usr/share/doc/dvr-viewer/README.txt"
../release/notices.sh desktop linux desktop,production,webkit2_41 > "$ROOT/usr/share/doc/dvr-viewer/THIRD-PARTY-NOTICES.txt"
chmod 644 "$ROOT/usr/share/doc/dvr-viewer/THIRD-PARTY-NOTICES.txt"
install -Dm644 build/linux/icon-256.png "$ROOT/usr/share/icons/hicolor/256x256/apps/dvr-viewer.png"
install -Dm644 build/linux/icon-128.png "$ROOT/usr/share/icons/hicolor/128x128/apps/dvr-viewer.png"
install -Dm644 build/linux/icon-48.png "$ROOT/usr/share/icons/hicolor/48x48/apps/dvr-viewer.png"

# The DVR Viewer package repository, so updates come with the system's updates. Packages of
# test versions (0.1.0-beta.1…) use the "testing" channel, which also gets releases.
REPO_URL=${REPO_URL:-https://dlfarl2.github.io/DVR-Viewer}
CHANNEL=stable; [[ "$VERSION" == *-* ]] && CHANNEL=testing
KEY=../release/keys/dvr-viewer-repo.asc
SIZE_KB=$(du -sk "$ROOT" | cut -f1)

# .deb
DEB="$OUT/deb"; mkdir -p "$DEB"; cp -a "$ROOT/." "$DEB/"; mkdir -p "$DEB/DEBIAN"
cat > "$DEB/DEBIAN/control" <<CONTROL
Package: dvr-viewer
Version: $PKGVER
Architecture: $DEBARCH
Maintainer: DVR Viewer <https://github.com/dlfarl2/DVR-Viewer>
Installed-Size: $SIZE_KB
Depends: libgtk-3-0 | libgtk-3-0t64, libwebkit2gtk-4.1-0, pkexec | policykit-1
Recommends: ffmpeg
Section: video
Priority: optional
Homepage: https://github.com/dlfarl2/DVR-Viewer
Description: Viewer for Teswell DVR SD cards
 Plays the recordings on a Teswell vehicle DVR's SD card by date and time, camera by
 camera or side by side, with sound, GPS map and clip export. Read-only.
CONTROL
mkdir -p "$DEB/usr/share/keyrings" "$DEB/etc/apt/sources.list.d"
gpg --dearmor < "$KEY" > "$DEB/usr/share/keyrings/dvr-viewer.gpg"
chmod 644 "$DEB/usr/share/keyrings/dvr-viewer.gpg"
cat > "$DEB/etc/apt/sources.list.d/dvr-viewer.sources" <<SOURCES
# DVR Viewer updates ($CHANNEL channel). Installed with the dvr-viewer package.
# For test versions too, change "stable" to "testing" (or the reverse).
Types: deb
URIs: $REPO_URL/apt
Suites: $CHANNEL
Components: main
Signed-By: /usr/share/keyrings/dvr-viewer.gpg
SOURCES
chmod 644 "$DEB/etc/apt/sources.list.d/dvr-viewer.sources"
echo "/etc/apt/sources.list.d/dvr-viewer.sources" > "$DEB/DEBIAN/conffiles"
DEBFILE="$OUT/dvr-viewer_${PKGVER}_${DEBARCH}.deb"
dpkg-deb --root-owner-group -Zxz --build "$DEB" "$DEBFILE"

# .rpm (from the same files)
TOP="$PWD/$OUT/rpmbuild"; mkdir -p "$TOP"/{SPECS,BUILD,RPMS,SOURCES,SRPMS}
cat > "$TOP/SPECS/dvr-viewer.spec" <<SPEC
Name:           dvr-viewer
Version:        $PKGVER
Release:        1
Summary:        Viewer for Teswell DVR SD cards
License:        Proprietary
URL:            https://github.com/dlfarl2/DVR-Viewer
AutoReqProv:    no
%define _build_id_links none
Requires:       gtk3, webkit2gtk4.1, polkit
Recommends:     ffmpeg

%description
Plays the recordings on a Teswell vehicle DVR's SD card by date and time, camera by
camera or side by side, with sound, GPS map and clip export. Read-only.

%install
mkdir -p %{buildroot}
cp -a $PWD/$ROOT/. %{buildroot}/
install -Dm644 $PWD/$KEY %{buildroot}/etc/pki/rpm-gpg/RPM-GPG-KEY-dvr-viewer
mkdir -p %{buildroot}/etc/yum.repos.d
cat > %{buildroot}/etc/yum.repos.d/dvr-viewer.repo <<REPO
# DVR Viewer updates ($CHANNEL channel). Installed with the dvr-viewer package.
# For test versions too, change "stable" to "testing" in baseurl (or the reverse).
[dvr-viewer]
name=DVR Viewer
baseurl=$REPO_URL/rpm/$CHANNEL/\\\$basearch
enabled=1
gpgcheck=1
repo_gpgcheck=1
gpgkey=file:///etc/pki/rpm-gpg/RPM-GPG-KEY-dvr-viewer
REPO

%files
/usr/bin/dvr-viewer
/usr/share/applications/dvr-viewer.desktop
/usr/share/polkit-1/actions/com.dlfarl2.dvrviewer.policy
/usr/share/doc/dvr-viewer/README.txt
/usr/share/doc/dvr-viewer/THIRD-PARTY-NOTICES.txt
/usr/share/icons/hicolor/256x256/apps/dvr-viewer.png
/usr/share/icons/hicolor/128x128/apps/dvr-viewer.png
/usr/share/icons/hicolor/48x48/apps/dvr-viewer.png
/etc/pki/rpm-gpg/RPM-GPG-KEY-dvr-viewer
%config /etc/yum.repos.d/dvr-viewer.repo
SPEC
rpmbuild --quiet --define "_topdir $TOP" --target "$RPMARCH" -bb "$TOP/SPECS/dvr-viewer.spec"
cp "$TOP"/RPMS/*/*.rpm "$OUT/"
rm -rf "$DEB" "$TOP" "$ROOT" "$OUT/dvr-viewer"
ls -la "$OUT"
