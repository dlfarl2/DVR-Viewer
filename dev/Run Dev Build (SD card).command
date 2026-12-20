#!/bin/bash
# Double-click to update DVR Viewer from GitHub, build it, and read the inserted SD card.
# Reading the card directly needs your Mac password.
cd "$(dirname "$0")/.." || exit 1
source dev/update-and-build.sh || exit 1
echo "Reading the SD card needs your Mac password (typing won't show on screen)."
sudo ./dvrviewer-dev
