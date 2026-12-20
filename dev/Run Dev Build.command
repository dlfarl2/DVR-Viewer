#!/bin/bash
# Double-click to update DVR Viewer from GitHub, build it, and open your test card image
# (~/dvr-sample by default; set DVR_SOURCE to use another image or folder).
# Opening an image or folder doesn't need your password.
cd "$(dirname "$0")/.." || exit 1
source dev/update-and-build.sh || exit 1
SRC="${DVR_SOURCE:-$HOME/dvr-sample}"
echo "Opening $SRC"
./dvrviewer-dev "$SRC"
