#!/bin/sh
# Prints the section of one version in CHANGELOG.md, without its heading: the notes of the GitHub release.
#
#   packaging/release-notes.sh <version> [changelog]
#
# It fails when the changelog has no such section, or an empty one.
set -eu

if [ $# -lt 1 ] || [ $# -gt 2 ]; then
  echo "usage: release-notes.sh <version> [changelog]" >&2
  exit 2
fi
changelog=${2:-$(dirname "$0")/../CHANGELOG.md}

awk -v heading="## [$1]" '
  /^## / { inside = (index($0, heading) == 1); next }
  inside && (seen || /[^ \t\r]/) { seen = 1; print }
  END { exit !seen }
' "$changelog" || {
  echo "release-notes: no text for version $1 in $changelog" >&2
  exit 1
}
