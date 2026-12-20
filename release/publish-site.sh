#!/bin/bash
# Adds a release's Linux packages to the package repositories in the releases site (the
# gh-pages branch of this repository) and signs their indexes.
#   release/publish-site.sh <site folder> <folder with .deb/.rpm> <version> <GPG key fingerprint>
# Layout:
#   apt/pool/main (releases), apt/pool/test (test versions), apt/dists/{stable,testing}
#   rpm/{stable,testing}/{x86_64,aarch64}
# "stable" has releases only; "testing" has releases and test versions. The newest 3
# packages per architecture are kept in each place.
# Needs: apt-ftparchive (apt-utils), createrepo_c, gpg with the key imported.
set -euo pipefail
SITE=$(cd "$1" && pwd) PKGS=$(cd "$2" && pwd) VERSION=$3 FPR=$4
POOL=main; [[ "$VERSION" == *-* ]] && POOL=test
KEEP=3
sign() { # Release file -> InRelease, Release.gpg (or a detached .asc for rpm)
  gpg --batch --yes --local-user "$FPR" "$@"
}
prune() { # dir pattern: keep the newest $KEEP files matching pattern
  { ls "$1" | grep -E "$2" || true; } | sort -V | head -n -$KEEP | while read -r f; do rm -f "$1/$f"; done
}

# --- apt ---
mkdir -p "$SITE/apt/pool/$POOL"
cp "$PKGS"/*.deb "$SITE/apt/pool/$POOL/"
for a in amd64 arm64; do prune "$SITE/apt/pool/$POOL" "_${a}\.deb$"; done
cd "$SITE/apt"
for suite in stable testing; do
  dirs="pool/main"; [ "$suite" = testing ] && dirs="pool/main pool/test"
  for a in amd64 arm64; do
    d="dists/$suite/main/binary-$a"; mkdir -p "$d"
    : > "$d/Packages"
    for p in $dirs; do [ -d "$p" ] && apt-ftparchive --arch "$a" packages "$p" >> "$d/Packages"; done
    gzip -9kf "$d/Packages"
  done
  apt-ftparchive -o APT::FTPArchive::Release::Origin="DVR Viewer" -o APT::FTPArchive::Release::Label="DVR Viewer" \
    -o APT::FTPArchive::Release::Suite="$suite" -o APT::FTPArchive::Release::Codename="$suite" \
    -o APT::FTPArchive::Release::Architectures="amd64 arm64" -o APT::FTPArchive::Release::Components=main \
    release "dists/$suite" > "dists/$suite/Release.new"
  mv "dists/$suite/Release.new" "dists/$suite/Release"
  sign --clearsign -o "dists/$suite/InRelease" "dists/$suite/Release"
  sign -abs -o "dists/$suite/Release.gpg" "dists/$suite/Release"
done

# --- rpm ---
for ch in stable testing; do
  [ "$ch" = stable ] && [ "$POOL" = test ] && continue
  for a in x86_64 aarch64; do
    d="$SITE/rpm/$ch/$a"; mkdir -p "$d"
    ls "$PKGS"/*."$a".rpm >/dev/null 2>&1 || continue
    cp "$PKGS"/*."$a".rpm "$d/"
    prune "$d" "\.$a\.rpm$"
    rm -rf "$d/repodata"
    createrepo_c -q "$d"
    sign --armor --detach-sign -o "$d/repodata/repomd.xml.asc" "$d/repodata/repomd.xml"
  done
done
echo "Published $VERSION ($POOL) to $SITE"
