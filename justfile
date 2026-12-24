set shell := ["bash", "-euo", "pipefail", "-c"]

modules := ". author cmd/dkcp"
staticcheck := "honnef.co/go/tools/cmd/staticcheck@v0.8.2"
govulncheck := "golang.org/x/vuln/cmd/govulncheck@v1.11.0"
# The documents that must have a unit in knowledge.yaml. The single proposals and docs/findings-inbox are left out: they are
# reached from the README of the proposals and from docs/spec-findings.md, which have one.
manifest_scan := "--include README.md --include .claude/CLAUDE.md --include 'docs/*.md' --include 'docs/user/*.md' --include 'docs/developer/*.md' --include 'docs/proposals/*/README.md' --include conformance/proposed/README.md"
goreleaser := "github.com/goreleaser/goreleaser/v2@v2.20.6"

# The full offline verification: format, vet, lint, tests with the race detector.
default: check

check: fmt-check vet lint manifest-check test

# Format all Go files in place.
fmt:
    gofmt -w $(git ls-files '*.go')

# Fail if any tracked or new Go file is not gofmt-clean.
fmt-check:
    @unformatted=$(gofmt -l $(git ls-files --cached --others --exclude-standard '*.go')); \
    if [ -n "$unformatted" ]; then echo "Unformatted Go files:"; echo "$unformatted"; exit 1; fi

vet:
    @for m in {{modules}}; do (cd "$m" && go vet ./...); done

lint:
    @for m in {{modules}}; do (cd "$m" && go run {{staticcheck}} ./...); done

test:
    @for m in {{modules}}; do (cd "$m" && go test -race -count=1 ./...); done

# One part of `check`, for CI, which runs the parts at the same time: static, commands (the author and dkcp
# modules), core-1, core-2 or core-rest. core-rest is every package of the core that the other two do not name, so
# a new package is always tested.
check-part part:
    @core1="render governance trust"; core2="query sync compose"; \
    case "{{part}}" in \
      static) just fmt-check vet lint manifest-check ;; \
      commands) for m in author cmd/dkcp; do (cd "$m" && go test -race -count=1 ./...); done ;; \
      core-1) go test -race -count=1 $(printf './%s ' $core1) ;; \
      core-2) go test -race -count=1 $(printf './%s ' $core2) ;; \
      core-rest) go test -race -count=1 $(go list ./... | grep -vxE "$(go list -m)/($(echo $core1 $core2 | tr ' ' '|'))") ;; \
      *) echo "unknown part {{part}}"; exit 2 ;; \
    esac

# Bring the hashes and sizes in knowledge.yaml up to date with the documents it describes.
manifest:
    @cd cmd/dkcp && go run . sync --write ../../knowledge.yaml

# Fail if knowledge.yaml and its documents no longer agree, or a new document has no unit.
manifest-check:
    @cd cmd/dkcp && go run . validate --check-files ../../knowledge.yaml && go run . check {{manifest_scan}} ../../knowledge.yaml

# Check links, front matter and language of the documentation and the website. The rules are in the skill dkcp-site.
docs-check:
    @python3 -I .claude/skills/dkcp-site/scripts/check-md.py docs --width 1000 --skip findings-inbox --skip proposals
    @python3 -I .claude/skills/dkcp-site/scripts/check-language.py README.md docs/*.md docs/user docs/developer site/README.md site/content

# Known vulnerabilities in dependencies. Needs the network.
vuln:
    @for m in {{modules}}; do (cd "$m" && go run {{govulncheck}} ./...); done

# The upstream conformance suite and the proposed fixtures.
conformance:
    go test -count=1 -run 'Conformance|VendoredUpstream' ./...

# Build the reference implementations at the pinned upstream tag under .interop/. Needs Node and npm; builds the
# Python and Java parsers too when python3, java and mvn are present. See docs/interop.md.
interop-setup:
    ./internal/interop/setup.sh

# Run dkcp and the reference implementations over every input, rewrite the records under testdata/interop and write
# docs/interop-report.md. Fails when an answer of dkcp differs from the reference and the difference is not
# classified, when a classified difference is gone, or when a file differs from the committed one. Needs
# `just interop-setup` first; see docs/interop.md.
interop *args: build
    go run ./internal/interop/cmd/interop run {{args}}
    go run ./internal/interop/cmd/interop smoke bin/dkcp
    @if [ -n "$(git status --porcelain -- testdata/interop docs/interop-report.md)" ]; then \
        echo "interop: the result differs from the committed files:"; \
        git status --short -- testdata/interop docs/interop-report.md; exit 1; \
    fi
    @echo "interop: the committed records and the report are reproduced"

# Regenerate the list of diagnostic codes (docs/diagnostics.md and the table of `dkcp explain`) and the third-party
# notices (packaging/THIRD_PARTY_NOTICES.txt). A test fails when they are out of date.
generate:
    cd cmd/dkcp && go generate ./...

# Build the command-line tool into bin/.
build:
    cd cmd/dkcp && go build -o ../../bin/dkcp .

# Build every archive and package of the current commit into dist/, as a snapshot: nothing is uploaded, and the run
# has no token it could upload with. See docs/packaging.md.
package:
    env -u GITHUB_TOKEN -u GITLAB_TOKEN -u GITEA_TOKEN go run {{goreleaser}} release --snapshot --clean

# The same for a release, which needs a clean checkout of its tag. It uploads nothing either; the workflow `release`
# creates the draft release.
package-release:
    env -u GITHUB_TOKEN -u GITLAB_TOKEN -u GITEA_TOKEN go run {{goreleaser}} release --clean

# Install what `just package` built and run it: the Linux packages in containers, the archive on this system.
# Needs Docker.
package-check:
    @for part in ubuntu debian alpine archive; do just package-check-part "$part"; done

# One part of `package-check`, for CI, which runs the parts at the same time.
package-check-part part:
    ./packaging/check.sh {{part}}

# Run the smoke test of the packages on a build of the working tree.
smoke: build
    ./packaging/smoke.sh bin/dkcp
