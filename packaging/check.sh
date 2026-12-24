#!/bin/sh
# Installs what "just package" built in dist/ and runs packaging/smoke.sh with it.
#
#   packaging/check.sh ubuntu|debian|alpine    the Linux package, in a container without a network
#   packaging/check.sh archive                 the plain archive, on this system
#
# With DKCP_CHECK_NOTARIZED=1, "archive" on macOS requires a notarised binary signed with a Developer ID.
# No network is a check too: the packages must need nothing but themselves.
set -eu

fail() {
  echo "check: $1" >&2
  exit 1
}

[ $# -eq 1 ] || fail "usage: check.sh ubuntu|debian|alpine|archive"
part=$1
here=$(cd "$(dirname "$0")" && pwd)
dist=$(cd "$here/.." && pwd)/dist
[ -f "$dist/SHA256SUMS" ] || fail "no dist/SHA256SUMS; run \"just package\" first"

# artifact <os> <arch> <extension>: sets file and version, after a check of the file against SHA256SUMS.
artifact() {
  set -- "$dist"/dkcp_*_"$1_$2.$3"
  [ $# -eq 1 ] && [ -f "$1" ] || fail "want one file $1 in dist/"
  file=$(basename "$1")
  version=${file#dkcp_}
  version=${version%%_*}
  want=$(grep -F -e "  $file" "$dist/SHA256SUMS" | cut -d ' ' -f 1)
  if command -v sha256sum >/dev/null 2>&1; then
    got=$(sha256sum <"$1" | cut -d ' ' -f 1)
  else
    got=$(shasum -a 256 <"$1" | cut -d ' ' -f 1)
  fi
  [ -n "$want" ] && [ "$want" = "$got" ] || fail "$file: the checksum is $got and SHA256SUMS says $want"
}

# container <image> <extension> <install command> <command that lists the files of the package>
container() {
  platform=linux/$arch
  artifact linux "$arch" "$2"
  echo "check: $file in $1 ($platform)"
  docker run --rm --network none --platform "$platform" \
    --volume "$dist:/dist:ro" --volume "$here:/packaging:ro" --env "PACKAGE=/dist/$file" \
    "$1" sh -euc "
      $3
      $4 | grep -q usr/share/doc/dkcp/THIRD_PARTY_NOTICES.txt || { echo 'check: the package has no third-party notices' >&2; exit 1; }
      $4 | grep -q usr/share/doc/dkcp/LICENSE || { echo 'check: the package has no licence' >&2; exit 1; }
      sh /packaging/smoke.sh \"\$(command -v dkcp)\" '$version'"
}

# signature checks the identifier and the hardened runtime in $work/signature, the output of codesign --display.
signature() {
  grep -q '^Identifier=io.descoped.dkcp$' "$work/signature" && grep -q 'flags=.*runtime' "$work/signature" ||
    { cat "$work/signature" >&2; fail "the signature has the wrong identifier or no hardened runtime"; }
}

# archive checks the archive for this system, on this system.
archive() {
  case $(uname -m) in
    arm64 | aarch64) arch=arm64 ;;
    x86_64 | amd64) arch=amd64 ;;
    *) fail "no archive is checked on $(uname -m)" ;;
  esac
  work=$(mktemp -d)
  trap 'rm -rf "$work"' EXIT
  case $(uname -s) in
    Darwin) artifact darwin "$arch" tar.gz ;;
    Linux) artifact linux "$arch" tar.gz ;;
    *) fail "no archive is checked on $(uname -s)" ;;
  esac
  echo "check: $file on $(uname -s)"
  tar -xzf "$dist/$file" -C "$work"
  for name in dkcp LICENSE THIRD_PARTY_NOTICES.txt CHANGELOG.md; do
    [ -f "$work/$name" ] || fail "the archive has no $name"
  done
  "$here/smoke.sh" "$work/dkcp" "$version"

  if [ "$(uname -s)" = Darwin ] && [ "${DKCP_CHECK_NOTARIZED:-}" = 1 ]; then
    codesign --display --verbose=2 "$work/dkcp" 2>"$work/signature"
    grep -q '^Authority=Developer ID Application: ' "$work/signature" ||
      { cat "$work/signature" >&2; fail "the binary has no Developer ID signature"; }
    signature
    codesign --verify --strict --check-notarization -R=notarized "$work/dkcp" || fail "the binary is not notarised"
    echo "check: signed with a Developer ID and notarised"
  elif [ "$(uname -s)" = Darwin ]; then
    # An archive that was built on Linux is not signed by the script, so the script and the hardened runtime are
    # tried here. Ad hoc only, whatever the environment says.
    DKCP_SIGN_IDENTITY='' "$here/sign-macos.sh" darwin "$work/dkcp"
    codesign --display --verbose=2 "$work/dkcp" 2>"$work/signature"
    signature
    "$here/smoke.sh" "$work/dkcp" "$version"
  fi
}

case $part in
  archive)
    archive
    exit
    ;;
  *) arch=$(docker version --format '{{.Server.Arch}}') ;;
esac
case $part in
  # Debian 11 has the oldest dpkg that is tested.
  ubuntu) container ubuntu:24.04 deb 'apt-get -qq install "$PACKAGE"' 'dpkg --listfiles dkcp' ;;
  debian) container debian:11 deb 'apt-get -qq install "$PACKAGE"' 'dpkg --listfiles dkcp' ;;
  alpine) container alpine:3.25 apk 'apk add --no-network --allow-untrusted "$PACKAGE"' 'apk info --contents dkcp' ;;
  *) fail "unknown part $part" ;;
esac
