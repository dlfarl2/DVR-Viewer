#!/bin/sh
# Makes the two short H.264 clips the generated test card is built from
# (internal/testcard/testdata: cam1080.h264 and cam720.h264): a moving test pattern, 4 s, one
# keyframe a second (each with its own SPS and PPS) so each second can be one camera's
# video in the card's 64 KiB packets. Needs ffmpeg with libx264. The clips are made-up
# pictures, not recordings; they only need regenerating if this script changes.
set -e
out=${1:-$(dirname "$0")/../internal/testcard/testdata}
mkdir -p "$out"
clip() { # size bitrate file
  ffmpeg -v error -y -f lavfi -i "testsrc2=size=$1:rate=25" -t 4 -c:v libx264 -profile:v main \
    -preset slow -g 25 -keyint_min 25 -sc_threshold 0 -bf 0 -b:v "$2" -maxrate "$3" -bufsize "$3" \
    -pix_fmt yuv420p -f h264 "$out/$4"
}
clip 1920x1080 800k 900k cam1080.h264
clip 1280x720 500k 600k cam720.h264
ls -l "$out"/cam*.h264
