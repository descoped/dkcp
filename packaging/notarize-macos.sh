#!/bin/sh
# Notarises the macOS binary of the archive in dist/: submits it to Apple, waits for the result and checks the ticket.
#
#   packaging/notarize-macos.sh
#
# DKCP_NOTARY_KEY is the file with the private key of the App Store Connect API (.p8), DKCP_NOTARY_KEY_ID its ID and
# DKCP_NOTARY_ISSUER its issuer.
#
# Apple's ticket belongs to the code signature, so the archive does not change. A ticket cannot be stapled to a plain
# executable: macOS gets it from Apple when the program runs for the first time.
set -eu

fail() {
  echo "notarize-macos: $1" >&2
  exit 1
}

for name in DKCP_NOTARY_KEY DKCP_NOTARY_KEY_ID DKCP_NOTARY_ISSUER; do
  eval "value=\${$name:-}"
  [ -n "$value" ] || fail "$name is not set"
done
[ -f "$DKCP_NOTARY_KEY" ] || fail "DKCP_NOTARY_KEY is not a file"

dist=$(cd "$(dirname "$0")/.." && pwd)/dist
set -- "$dist"/dkcp_*_darwin_arm64.tar.gz
[ $# -eq 1 ] && [ -f "$1" ] || fail "want one macOS archive in dist/"

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir "$work/dkcp"
tar -xzf "$1" -C "$work/dkcp" dkcp
ditto -c -k "$work/dkcp" "$work/dkcp.zip"

notarytool() {
  xcrun notarytool "$@" --key "$DKCP_NOTARY_KEY" --key-id "$DKCP_NOTARY_KEY_ID" --issuer "$DKCP_NOTARY_ISSUER"
}

notarytool submit "$work/dkcp.zip" --wait --timeout 45m --output-format json >"$work/result" || {
  cat "$work/result" >&2
  fail "the submission failed"
}
id=$(plutil -extract id raw -o - "$work/result")
status=$(plutil -extract status raw -o - "$work/result")
echo "notarize-macos: submission $id: $status"
if [ "$status" != Accepted ]; then
  notarytool log "$id" >&2 || true
  fail "Apple did not accept the binary"
fi
codesign --verify --strict --check-notarization -R=notarized "$work/dkcp/dkcp" || fail "no ticket for the binary"
