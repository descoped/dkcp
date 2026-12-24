#!/bin/sh
# Checks that a Homebrew cask is the cask of one release: its version, and the checksum of each archive.
#
#   packaging/check-cask.sh <cask> <version> <SHA256SUMS of the release>
set -eu

fail() {
  echo "check-cask: $1" >&2
  exit 1
}

[ $# -eq 3 ] || fail "usage: check-cask.sh <cask> <version> <SHA256SUMS>"
cask=$1
version=$2
sums=$3

got=$(sed -n 's/^  version "\(.*\)"$/\1/p' "$cask")
[ "$got" = "$version" ] || fail "the cask has version $got, not $version"
for platform in darwin_arm64 linux_amd64 linux_arm64; do
  want=$(awk -v file="dkcp_${version}_$platform.tar.gz" '$2 == file { print $1 }' "$sums")
  [ -n "$want" ] || fail "SHA256SUMS has no archive for $platform"
  # The checksum of a platform is the last sha256 before its url.
  got=$(awk -v platform="_$platform.tar.gz" '
    /^ *sha256 "/ { split($0, part, "\""); sum = part[2] }
    /^ *url "/ && index($0, platform) { print sum }
  ' "$cask")
  [ "$got" = "$want" ] || fail "the checksum of $platform is ${got:-missing}, not $want"
done
echo "check-cask: $version, all checksums match"
