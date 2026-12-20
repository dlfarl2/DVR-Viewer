#!/bin/bash
# Prints the license notices of everything built into DVR Viewer for one platform: Go and
# the Go modules it uses (from `go list`), plus the web libraries in dvr/web.
#   release/notices.sh <module dir> <GOOS> <build tags>   (run from the repository root)
# e.g. release/notices.sh desktop darwin desktop,production
set -euo pipefail
ROOT=$(cd "$(dirname "$0")/.." && pwd)
MODDIR=$1 GOOS_=$2 TAGS=${3:-}

cat <<HEAD
DVR Viewer - third-party notices
================================

DVR Viewer itself is in the public domain (the Unlicense). It is built with the
components below, which keep their own licenses. Their license texts follow.

HEAD

section() { printf '\n%s\n%s\n\n' "$1" "$(printf '%*s' ${#1} '' | tr ' ' '-')"; }

section "Go programming language and standard library (https://go.dev)"
cat "$(go env GOROOT)/LICENSE"

cd "$ROOT/$MODDIR"
GOOS=$GOOS_ CGO_ENABLED=1 go list -deps -tags "$TAGS" \
  -f '{{with .Module}}{{if not .Main}}{{.Path}}|{{.Version}}|{{if .Replace}}{{.Replace.Dir}}{{else}}{{.Dir}}{{end}}{{end}}{{end}}' ./... |
  { grep -v '^github.com/dlfarl2/dvr-viewer|' || true; } | sort -u | while IFS='|' read -r path version dir; do
    [ -n "$dir" ] || continue
    lic=$(ls "$dir" 2>/dev/null | grep -iE '^(licen[cs]e|copying|notice)(\.(md|txt))?$' | head -3 || true)
    section "$path $version"
    if [ -z "$lic" ]; then echo "(license file not found; see https://$path)"; continue; fi
    for f in $lic; do cat "$dir/$f"; echo; done
  done

section "JMuxer (https://github.com/samirkumardas/jmuxer)"
cat "$ROOT/dvr/web/jmuxer-LICENSE.txt"
section "Leaflet (https://leafletjs.com)"
cat "$ROOT/dvr/web/leaflet-LICENSE.txt"
section "Noto Sans SC, TC and JP fonts, cut down to the characters DVR Viewer uses (https://github.com/google/fonts)"
cat "$ROOT/dvr/web/i18n/fonts/OFL.txt"
