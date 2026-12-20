#!/bin/bash
# Builds the Android app (needs Go, gomobile, the Android SDK/NDK, Java 17 and Gradle).
#   VERSION=0.1.0-beta.1 android/build-apk.sh <build number> [release]
# "release" signs with the release key in $DVR_KEYSTORE / $DVR_KEYSTORE_PASS; otherwise the
# development key in android/app/dev.keystore is used (test builds).
set -euo pipefail
cd "$(dirname "$0")/.."             # repository root
BUILD=${1:-0}
MODE=${2:-test}
VERSION=${VERSION:-$(cat VERSION)-dev.$BUILD}

# versionCode must grow with every release: 0.1.0-alpha.1 -> 10101, -beta.2 -> 10302,
# -rc.1 -> 10501, 0.1.0 -> 10900. Test builds use their build number.
if [ "$MODE" = release ]; then
  IFS=. read -r MA MI PA <<<"${VERSION%%-*}"
  PRE=${VERSION#*-}; [ "$PRE" = "$VERSION" ] && PRE=""
  case "$PRE" in
    "") STAGE=900 ;;
    alpha.*) STAGE=$((100 + ${PRE#alpha.})) ;;
    beta.*) STAGE=$((300 + ${PRE#beta.})) ;;
    rc.*) STAGE=$((500 + ${PRE#rc.})) ;;
    *) echo "unknown pre-release $PRE"; exit 1 ;;
  esac
  CODE=$((MA * 1000000 + MI * 10000 + PA * 1000 + STAGE))
else
  CODE=$BUILD
fi

mkdir -p android/app/libs
gomobile bind -v -target=android -androidapi 29 \
  -ldflags "-X github.com/dlfarl2/dvr-viewer/dvr.Version=$VERSION" \
  -o android/app/libs/mobile.aar ./mobile

mkdir -p android/app/src/main/assets
release/notices.sh . android "" > android/app/src/main/assets/THIRD-PARTY-NOTICES.txt

cd android
export DVR_VERSION="$VERSION" DVR_VERSION_CODE="$CODE"
mkdir -p ../out
if [ "$MODE" = release ]; then
  : "${DVR_KEYSTORE:?release builds need DVR_KEYSTORE}" "${DVR_KEYSTORE_PASS:?and DVR_KEYSTORE_PASS}"
  gradle assembleRelease --no-daemon --console=plain
  cp app/build/outputs/apk/release/app-release.apk "../out/DVR-Viewer-$VERSION-android.apk"
else
  gradle assembleDebug --no-daemon --console=plain
  cp app/build/outputs/apk/debug/app-debug.apk "../out/DVR-Viewer-android-$VERSION.apk"
fi
ls -la ../out
