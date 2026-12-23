#!/usr/bin/env bash
# Records what upstream's "kcp stats" prints for databases written by dkcp
# and for databases in upstream's own form, and compares "dkcp stats" with it.
#
# Usage, from the repository root, after building upstream's CLI as
# README.md beside this script describes:
#
#     cmd/dkcp/internal/usage/testdata/upstream/record.sh .interop/ref/cli/dist/cli.js
#
# It rewrites the *.stdout files, recorded-at.txt and transcript.txt here. HOME
# is a temporary directory for every run of upstream's CLI, which reads
# $HOME/.kcp/usage.db and has no flag for another path; the real ~/.kcp is
# never read or written.
set -euo pipefail

cli=$(cd "$(dirname "$1")" && pwd)/$(basename "$1")
here=$(cd "$(dirname "$0")" && pwd)
module=$(cd "$here/../../../.." && pwd)

work=$(mktemp -d)
trap 'rm -r "$work"' EXIT

(cd "$module" && go build -o "$work/dkcp" .)
(cd "$module" && DKCP_INTEROP_HOMES="$work/homes" go test -count=1 -run '^TestWriteInteropDatabases$' ./internal/cli >/dev/null)

strip_colours() { sed $'s/\x1b\\[[0-9;]*m//g'; }

now=$(date -u +%Y-%m-%dT%H:%M:%SZ)
printf '%s\n' "$now" > "$here/recorded-at.txt"
rm -f "$here"/*.stdout

failed=0
{
  echo "Recorded $now with $(cd "$(dirname "$cli")/.." && node -p 'const p = require("./package.json"); p.name + " " + p.version'), node $(node --version)."
  echo "Colour codes are removed from the text below; the .stdout files hold upstream's bytes."
  echo "kcp stats ran with HOME set to a temporary directory that holds the named database."
  while IFS=$'\t' read -r name database comparison args; do
    case "$name" in '#'*|'') continue ;; esac
    home="$work/homes/$database"
    # shellcheck disable=SC2086
    HOME="$home" node "$cli" stats $args > "$here/$name.stdout"
    # shellcheck disable=SC2086
    "$work/dkcp" stats --db "$home/.kcp/usage.db" $args > "$work/dkcp.out"
    echo
    echo "== $name: the \"$database\" database"
    echo "\$ kcp stats $args"
    strip_colours < "$here/$name.stdout"
    if strip_colours < "$here/$name.stdout" | cmp -s - "$work/dkcp.out"; then
      echo "\$ dkcp stats $args    # identical"
    elif [ "$comparison" = ties ]; then
      echo "\$ dkcp stats $args    # the same numbers; entries with equal counts in another order"
      cat "$work/dkcp.out"
    else
      echo "\$ dkcp stats $args    # DIFFERENT, and expected to be identical"
      cat "$work/dkcp.out"
      failed=1
    fi
  done < "$here/cases.tsv"
} > "$here/transcript.txt"

# The Go test is the judge of "the same numbers": it reads the files just
# recorded.
verdict=$(cd "$module" && go test -count=1 -run '^TestStatsMatchesRecordedUpstreamOutput$' ./internal/cli 2>&1) || failed=1
{
  echo
  echo "== go test -run TestStatsMatchesRecordedUpstreamOutput ./internal/cli"
  echo "$verdict"
} >> "$here/transcript.txt"

tail -3 "$here/transcript.txt"
exit "$failed"
