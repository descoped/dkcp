#!/usr/bin/env bash
# Builds the reference implementations of KCP at the pinned tag under .interop/.
#
# The sources are exported from the upstream checkout with `git archive`, so nothing is built, installed or written
# inside that checkout. Packages come from the public npm registry, PyPI and Maven Central; nothing else is fetched.
#
# Settings (environment variables):
#   KCP_UPSTREAM         path of the upstream checkout (default: ~/Code/cantara/knowledge-context-protocol)
#   INTEROP_SKIP_PYTHON  set to 1 to leave the Python parser out
#   INTEROP_SKIP_JAVA    set to 1 to leave the Java parser out
set -euo pipefail

tag="v0.34.0"
commit="b5d39abdcf7719c9145634c085b9ed5f3dfba514"
version="${tag#v}"
pyyaml_version="6.0.5" # upstream asks for pyyaml>=6.0; pinned here so that a rebuild gives the same parser

root="$(git rev-parse --show-toplevel)"
upstream="${KCP_UPSTREAM:-$HOME/Code/cantara/knowledge-context-protocol}"
work="$root/.interop"
ref="$work/ref"

say() { printf 'interop-setup: %s\n' "$*"; }
die() { printf 'interop-setup: %s\n' "$*" >&2; exit 1; }

[ -d "$upstream/.git" ] || [ -f "$upstream/.git" ] || die "no git checkout at $upstream (set KCP_UPSTREAM)"
actual="$(git -C "$upstream" rev-parse --verify --quiet "$tag^{commit}")" || die "tag $tag not found in $upstream"
[ "$actual" = "$commit" ] || die "tag $tag is $actual in $upstream, expected $commit"

command -v node >/dev/null || die "node is required"
command -v npm >/dev/null || die "npm is required"

# A fresh export every time: a build never sees files left by an earlier one.
case "$ref" in "$root"/.interop/ref) ;; *) die "refusing to remove $ref" ;; esac
rm -rf "$ref"
mkdir -p "$ref"
git -C "$upstream" archive "$tag" cli shared parsers bridge/typescript | tar -x -C "$ref"

# --- TypeScript command-line tool (npm package @cantara.no/kcp, binary kcp) ---
# --ignore-scripts: no package's install script runs. The only one that matters is the native build of
# better-sqlite3, which `kcp stats` alone loads; validate and query do not need it.
say "building the TypeScript CLI"
(cd "$ref/cli" && npm ci --ignore-scripts --no-audit --no-fund --loglevel=error && npm run --silent build)
cli_banner="$(node "$ref/cli/dist/cli.js" --help 2>&1 | sed -n '2p')"
[ "$cli_banner" = "KCP Developer CLI — v$version" ] || die "the built kcp reports '$cli_banner', expected v$version"

# --- TypeScript MCP bridge (npm package kcp-mcp) ---
say "building the TypeScript MCP bridge"
(cd "$ref/bridge/typescript" && npm ci --ignore-scripts --no-audit --no-fund --loglevel=error && npm run --silent build)
bridge_version="$(node -p 'require(process.argv[1]).version' "$ref/bridge/typescript/package.json")"
[ "$bridge_version" = "$version" ] || die "the bridge package is $bridge_version, expected $version"
[ -f "$ref/bridge/typescript/dist/cli.js" ] || die "the bridge did not build"

# --- Python parser (package kcp) ---
python_built=false
python_version=""
if [ "${INTEROP_SKIP_PYTHON:-0}" = 1 ]; then
    say "skipping the Python parser (INTEROP_SKIP_PYTHON=1)"
elif ! command -v python3 >/dev/null; then
    say "skipping the Python parser: python3 not found"
else
    say "building the Python parser"
    case "$work/py" in "$root"/.interop/py) ;; *) die "refusing to remove $work/py" ;; esac
    rm -rf "$work/py"
    python3 -m venv "$work/py"
    "$work/py/bin/python" -m pip install --quiet --disable-pip-version-check "pyyaml==$pyyaml_version"
    "$work/py/bin/python" -m pip install --quiet --disable-pip-version-check --no-deps "$ref/parsers/python"
    got="$("$work/py/bin/python" -c 'import importlib.metadata as m; print(m.version("kcp"))')"
    [ "$got" = "$version" ] || die "the Python parser is $got, expected $version"
    python_version="$("$work/py/bin/python" -c 'import platform; print(platform.python_version())')"
    python_built=true
fi

# --- Java parser (artifact no.cantara.kcp:kcp-parser) ---
java_built=false
java_version=""
maven_version=""
snakeyaml_version=""
if [ "${INTEROP_SKIP_JAVA:-0}" = 1 ]; then
    say "skipping the Java parser (INTEROP_SKIP_JAVA=1)"
elif ! command -v mvn >/dev/null || ! command -v java >/dev/null; then
    say "skipping the Java parser: java or mvn not found"
else
    say "building the Java parser"
    # An empty settings file: the user's own repositories, mirrors and credentials are not used, so every
    # artifact comes from Maven Central.
    printf '<settings/>\n' >"$work/maven-settings.xml"
    mvn --quiet --batch-mode --settings "$work/maven-settings.xml" -Dmaven.repo.local="$work/m2" \
        -DskipTests -f "$ref/parsers/java/pom.xml" package
    [ -f "$ref/parsers/java/target/kcp-parser-$version.jar" ] || die "the Java parser did not build"
    snakeyaml_jar="$(find "$work/m2/org/yaml/snakeyaml" -name 'snakeyaml-*.jar' | sort | tail -1)"
    [ -n "$snakeyaml_jar" ] || die "snakeyaml is not in the local Maven repository"
    snakeyaml_version="$(basename "$snakeyaml_jar" .jar)"
    snakeyaml_version="${snakeyaml_version#snakeyaml-}"
    java_version="$(java -XshowSettings:properties -version 2>&1 | sed -n 's/^ *java\.version = //p')"
    maven_version="$(mvn --version | sed -n '1s/^Apache Maven \([^ ]*\).*/\1/p')"
    java_built=true
fi

# What was built, and with what. The driver reads this file and copies it into the committed records.
cat >"$work/build.json" <<EOF
{
  "upstream": {"repository": "https://github.com/Cantara/knowledge-context-protocol", "tag": "$tag", "commit": "$commit"},
  "libraries": {
    "pyyaml": "$( [ "$python_built" = true ] && echo "$pyyaml_version" )",
    "snakeyaml": "$snakeyaml_version"
  },
  "toolchain": {
    "node": "$(node --version | sed 's/^v//')",
    "npm": "$(npm --version)",
    "python": "$python_version",
    "java": "$java_version",
    "maven": "$maven_version"
  },
  "built": {"kcp-cli": true, "kcp-mcp": true, "kcp-python": $python_built, "kcp-java": $java_built}
}
EOF
say "done: $(tr -d '\n' <"$work/build.json" | tr -s ' ')"
