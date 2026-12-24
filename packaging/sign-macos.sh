#!/bin/sh
# Signs one macOS binary. GoReleaser calls it after each build, before the archives are made.
#
#   packaging/sign-macos.sh <os> <file>
#
# DKCP_SIGN_IDENTITY names the certificate, "Developer ID Application: ...". With it the signature has a timestamp from
# Apple, which notarisation requires. Without it the signature is ad hoc: it names nobody, macOS runs the file on the
# machine that built it, and Gatekeeper refuses it when it was downloaded with a browser.
#
# Both signatures turn on the hardened runtime, so that what a snapshot is tested with is what a release has.
set -eu

if [ $# -ne 2 ]; then
  echo "usage: sign-macos.sh <os> <file>" >&2
  exit 2
fi
os=$1
file=$2
identity=${DKCP_SIGN_IDENTITY:-}

[ "$os" = darwin ] || exit 0

if ! command -v codesign >/dev/null 2>&1; then
  if [ -n "$identity" ]; then
    echo "sign-macos: DKCP_SIGN_IDENTITY is set and this system has no codesign; sign on macOS" >&2
    exit 1
  fi
  # The Go linker signs arm64 binaries ad hoc itself, because macOS runs no unsigned arm64 program.
  echo "sign-macos: no codesign on this system, not signed: $file (arm64 keeps the ad hoc signature of the Go linker)" >&2
  exit 0
fi

if [ -n "$identity" ]; then
  set -- --sign "$identity" --timestamp
else
  echo "sign-macos: no DKCP_SIGN_IDENTITY, signing ad hoc: $file" >&2
  set -- --sign - --timestamp=none
fi
codesign --force "$@" --options runtime --identifier io.descoped.dkcp "$file"
codesign --verify --strict "$file"
