#!/bin/bash
# Double-click this file to start DVR Viewer on a Mac.
cd "$(dirname "$0")" || exit 1
if [ "$(uname -m)" = "arm64" ]; then APP=./dvrviewer-mac-arm64; else APP=./dvrviewer-mac-intel; fi
chmod +x "$APP" 2>/dev/null
xattr -d com.apple.quarantine "$APP" 2>/dev/null
echo "DVR Viewer reads the SD card directly, which needs your Mac password."
echo "(Typing won't show on screen - type the password and press Return.)"
echo
sudo "$APP" "$@"
