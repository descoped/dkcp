#!/bin/sh
# Runs an installed dkcp once through its main commands: version, init, validate, query, and one request to its MCP
# server over standard input and output. It says whether the program works on this system, not whether it is correct.
#
#   packaging/smoke.sh <dkcp binary> [expected version]
#
# It needs a POSIX shell and grep only, because it runs in minimal containers and in Git Bash on Windows.
set -eu

if [ $# -lt 1 ] || [ $# -gt 2 ]; then
  echo "usage: smoke.sh <dkcp binary> [expected version]" >&2
  exit 2
fi
case $1 in
  /* | [A-Za-z]:*) dkcp=$1 ;;
  *) dkcp=$PWD/$1 ;;
esac
want=${2:-}

fail() {
  echo "smoke: $1" >&2
  shift
  for file in "$@"; do cat "$file" >&2; done
  exit 1
}

# contains <file> <basic regular expression>
contains() { grep -q -e "$2" "$1" || fail "no match for '$2' in the output:" "$1"; }

work=$(mktemp -d)
# Windows does not remove the directory a program stands in.
trap 'cd / && rm -rf "$work"' EXIT
cd "$work"
mkdir project out
cd project

"$dkcp" version >../out/version || fail "version failed" ../out/version
cat ../out/version
[ -z "$want" ] || [ "$(head -n 1 ../out/version | tr -d '\r')" = "dkcp $want" ] || fail "the version is not $want" ../out/version
"$dkcp" version --json >../out/version.json || fail "version --json failed" ../out/version.json
contains ../out/version.json '"commit": "[0-9a-f]\{40\}"'
contains ../out/version.json '"go_version": "go1'

mkdir docs
printf '# Example\n\nWhat the example project is.\n' >README.md
printf '# Deploying the service\n\nThe service goes to production on Tuesdays.\n' >docs/deploy.md

"$dkcp" init --write >../out/init 2>&1 || fail "init --write failed" ../out/init
[ -f knowledge.yaml ] || fail "init wrote no knowledge.yaml" ../out/init

"$dkcp" validate >../out/validate 2>&1 || fail "validate failed" ../out/validate
contains ../out/validate 'knowledge.yaml: valid'

"$dkcp" query "deploying the service" >../out/query 2>&1 || fail "query failed" ../out/query
contains ../out/query 'docs-deploy'

# The client keeps standard input open until the answer is there: the end of the input ends the server.
{
  printf '%s\n' \
    '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"smoke","version":"0"}}}' \
    '{"jsonrpc":"2.0","method":"notifications/initialized"}' \
    '{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"get_unit","arguments":{"unit_id":"docs-deploy"}}}'
  tries=0
  until grep -q '"id":2' ../out/mcp 2>/dev/null || [ "$tries" -ge 30 ]; do
    tries=$((tries + 1))
    sleep 1
  done
} | "$dkcp" mcp knowledge.yaml >../out/mcp 2>../out/mcp.log || fail "mcp failed" ../out/mcp ../out/mcp.log
grep -q '"id":2.*production on Tuesdays' ../out/mcp || fail "mcp did not return the unit" ../out/mcp ../out/mcp.log

echo "smoke: version, init, validate, query and mcp work"
