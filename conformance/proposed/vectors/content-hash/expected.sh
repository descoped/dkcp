#!/bin/sh
# The digest of a unit path as SPEC §4.21.1 defines it, computed with find,
# sort and shasum: the independent computation behind content-hash.json.
#
#   expected.sh <file-or-directory> [256|384|512]
#
# File names with a newline are not supported.
set -eu
target=$1
bits=${2:-256}
if [ -f "$target" ]; then
  shasum -a "$bits" < "$target" | cut -d' ' -f1
else
  cd "$target"
  # find lists regular files only and does not follow symbolic links.
  # LC_ALL=C sorts bytewise. Sorting the paths orders the entries, because
  # the NUL after a path sorts before every byte a path can hold.
  find . -type f | sed 's|^\./||' | LC_ALL=C sort | while IFS= read -r f; do
    printf '%s\0%s\n' "$f" "$(shasum -a "$bits" < "$f" | cut -d' ' -f1)"
  done | shasum -a "$bits" | cut -d' ' -f1
fi
