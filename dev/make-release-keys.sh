#!/bin/bash
# Creates the keys that sign public releases, once. Run on your own computer, not in CI.
#   dev/make-release-keys.sh <output folder>
# Creates in the folder:
#   update-signing.pem        Ed25519 key that signs the update information the apps check
#   update-signing.pub.txt    its public key (base64), built into the apps
#   repo-signing.asc          GPG key (RSA 4096) that signs the Linux package repositories
#   repo-signing.pub.asc      its public key, shipped in the .deb/.rpm packages
#   android-release.p12       Android signing key (PKCS12) and android-release.pass.txt
#   RELEASE_KEYS-secret.txt   all of the above in one line, for the GitHub secret RELEASE_KEYS
# Keep a backup of the folder somewhere safe: losing it means installed copies can't be
# updated (Android) or stop trusting updates (Linux, update checks) until reinstalled.
# Needs: openssl, gpg, keytool (Java), tar, base64.
set -euo pipefail
OUT=${1:?usage: make-release-keys.sh <output folder>}
mkdir -p "$OUT"
cd "$OUT"
if [ -e update-signing.pem ] || [ -e repo-signing.asc ] || [ -e android-release.p12 ]; then
  echo "Keys already exist in $OUT; not overwriting them." >&2
  exit 1
fi
umask 077

# 1. Update information signing (Ed25519).
openssl genpkey -algorithm ed25519 -out update-signing.pem
openssl pkey -in update-signing.pem -pubout -outform DER | tail -c 32 | base64 > update-signing.pub.txt

# 2. Package repository signing (GPG, RSA 4096, no expiry, no passphrase: it lives in GitHub secrets).
export GNUPGHOME=$(mktemp -d)
gpg --batch --quiet --gen-key <<EOF
Key-Type: RSA
Key-Length: 4096
Key-Usage: sign
Name-Real: DVR Viewer Releases
Name-Comment: package signing
Expire-Date: 0
%no-protection
%commit
EOF
gpg --batch --armor --export-secret-keys "DVR Viewer Releases" > repo-signing.asc
gpg --batch --armor --export "DVR Viewer Releases" > repo-signing.pub.asc
gpg --batch --with-colons --fingerprint "DVR Viewer Releases" | awk -F: '/^fpr/{print $10; exit}' > repo-signing.fingerprint.txt
rm -rf "$GNUPGHOME"

# 3. Android release signing key (valid 100 years).
PASS=$(openssl rand -hex 24)
printf '%s' "$PASS" > android-release.pass.txt
keytool -genkeypair -noprompt -keystore android-release.p12 -storetype PKCS12 \
  -storepass "$PASS" -keypass "$PASS" -alias dvrviewer -keyalg RSA -keysize 4096 \
  -validity 36500 -dname "CN=DVR Viewer" >/dev/null 2>&1

# 4. One line for the GitHub secret.
tar -czf - update-signing.pem update-signing.pub.txt repo-signing.asc repo-signing.pub.asc \
  repo-signing.fingerprint.txt android-release.p12 android-release.pass.txt | base64 | tr -d '\n' > RELEASE_KEYS-secret.txt

echo "Done. Public update key: $(cat update-signing.pub.txt)"
echo "GPG fingerprint: $(cat repo-signing.fingerprint.txt)"
echo "Secret length: $(wc -c < RELEASE_KEYS-secret.txt) characters"
