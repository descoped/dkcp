#!/bin/sh
# Installs what "just package" built in dist/ and runs packaging/smoke.sh with it.
#
#   packaging/check.sh ubuntu|debian|fedora|alpine|arch    the Linux package, in a container without a network
#   packaging/check.sh archive                             the plain archive, on this system
#
# No network is a check too: the packages must need nothing but themselves.
set -eu

fail() {
  echo "check: $1" >&2
  exit 1
}

[ $# -eq 1 ] || fail "usage: check.sh ubuntu|debian|fedora|alpine|arch|archive"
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

# archive checks the archive for this system, on this system.
archive() {
  case $(uname -m) in
    arm64 | aarch64) arch=arm64 ;;
    x86_64 | amd64) arch=amd64 ;;
    *) fail "no archive is checked on $(uname -m)" ;;
  esac
  work=$(mktemp -d)
  trap 'rm -rf "$work"' EXIT
  binary=dkcp
  case $(uname -s) in
    Darwin) artifact darwin "$arch" tar.gz ;;
    Linux) artifact linux "$arch" tar.gz ;;
    MINGW* | MSYS*)
      artifact windows "$arch" zip
      binary=dkcp.exe
      ;;
    *) fail "no archive is checked on $(uname -s)" ;;
  esac
  echo "check: $file on $(uname -s)"
  case $file in
    # The tar that Windows ships reads zip files. Git Bash has GNU tar, which does not, and may have no unzip.
    *.zip) "$(cygpath -u "$SYSTEMROOT")/System32/tar.exe" -xf "$(cygpath -w "$dist/$file")" -C "$(cygpath -w "$work")" ;;
    *) tar -xzf "$dist/$file" -C "$work" ;;
  esac
  for name in "$binary" LICENSE THIRD_PARTY_NOTICES.txt CHANGELOG.md; do
    [ -f "$work/$name" ] || fail "the archive has no $name"
  done
  "$here/smoke.sh" "$work/$binary" "$version"

  if [ "$(uname -s)" = Darwin ]; then
    # An archive that was built on Linux is not signed by the script, so the script and the hardened runtime are
    # tried here. Ad hoc only, whatever the environment says.
    DKCP_SIGN_IDENTITY='' "$here/sign-macos.sh" darwin "$work/$binary"
    codesign --display --verbose "$work/$binary" 2>"$work/signature"
    grep -q '^Identifier=io.descoped.dkcp$' "$work/signature" && grep -q 'flags=.*runtime' "$work/signature" ||
      { cat "$work/signature" >&2; fail "the signature has the wrong identifier or no hardened runtime"; }
    "$here/smoke.sh" "$work/$binary" "$version"
  fi
}

case $part in
  archive)
    archive
    exit
    ;;
  # Arch Linux publishes its image for amd64 only.
  arch) arch=amd64 ;;
  *) arch=$(docker version --format '{{.Server.Arch}}') ;;
esac
case $part in
  # Debian 11 has the oldest dpkg that is tested, and Arch the newest tools of its own.
  ubuntu) container ubuntu:24.04 deb 'apt-get -qq install "$PACKAGE"' 'dpkg --listfiles dkcp' ;;
  debian) container debian:11 deb 'apt-get -qq install "$PACKAGE"' 'dpkg --listfiles dkcp' ;;
  # RPM 6 refuses a package without a signature; dnf installs a local one with a warning.
  fedora) container fedora:45 rpm 'dnf install --assumeyes --disablerepo="*" "$PACKAGE"' 'rpm --query --list dkcp' ;;
  alpine) container alpine:3.25 apk 'apk add --no-network --allow-untrusted "$PACKAGE"' 'apk info --contents dkcp' ;;
  arch) container archlinux:latest pkg.tar.zst 'pacman --upgrade --noconfirm "$PACKAGE"' 'pacman --query --list dkcp' ;;
  *) fail "unknown part $part" ;;
esac
