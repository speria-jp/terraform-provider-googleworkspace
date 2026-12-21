#!/usr/bin/env bash
set -euo pipefail

fail() {
  echo "$*" >&2
  exit 1
}

[[ $# == 2 && $2 =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || fail "Usage: $0 <dir> X.Y.Z"
cd -- "$1"
project=terraform-provider-googleworkspace
prefix=${project}_${2}
sums=${prefix}_SHA256SUMS

# Trust only public keys registered for this namespace, independent of the signer.
GNUPGHOME=$(mktemp -d)
export GNUPGHOME
trap 'rm -rf -- "$GNUPGHOME"' EXIT
keys_url='https://registry.terraform.io/v2/gpg-keys?filter%5Bnamespace%5D=speria-jp'
curl -fsSL "$keys_url" |
  jq -er '.data[].attributes | select(.namespace == "speria-jp") | ."ascii-armor"' |
  gpg --batch --import 2>/dev/null || fail "Could not import speria-jp keys from the Registry"
gpg --batch --no-auto-key-retrieve --verify "$sums.sig" "$sums" 2>/dev/null ||
  fail "Invalid signature for $sums"

# Restrict checksum lookups to release assets in this directory.
while read -r _ file || [[ -n $file ]]; do
  [[ $file == "${prefix}_"* && $file =~ ^[a-zA-Z0-9_.-]+$ ]] ||
    fail "Unexpected asset name in $sums: $file"
done < "$sums"
shasum -a 256 --check --strict "$sums"

while read -r _ file || [[ -n $file ]]; do
  [[ $file == *.zip ]] || continue
  binary=${project}_v${2}
  if [[ $file == "${prefix}_windows_"* ]]; then
    binary+=.exe
  fi
  entries=$(unzip -Z1 "$file" | LC_ALL=C sort)
  [[ $entries == $'LICENSE.txt\n'"$binary" ]] || fail "Unexpected contents in $file: $entries"
done < "$sums"
