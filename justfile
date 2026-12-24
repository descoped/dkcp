set shell := ["bash", "-euo", "pipefail", "-c"]

modules := ". author cmd/dkcp"
staticcheck := "honnef.co/go/tools/cmd/staticcheck@v0.8.2"
govulncheck := "golang.org/x/vuln/cmd/govulncheck@v1.11.0"

# The full offline verification: format, vet, lint, tests with the race detector.
default: check

check: fmt-check vet lint test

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

# Run the reference implementations over every input and rewrite the records under testdata/interop. Fails when
# the result differs from the committed records. Needs `just interop-setup` first; see docs/interop.md.
interop *args:
    go run ./internal/interop/cmd/interop run {{args}}
    @if [ -n "$(git status --porcelain -- testdata/interop)" ]; then \
        echo "interop: the records differ from the committed ones:"; git status --short -- testdata/interop; exit 1; \
    fi
    @echo "interop: the committed records are reproduced"

# Regenerate the list of diagnostic codes: docs/diagnostics.md and the table of `dkcp explain`. A test fails when
# they are out of date.
generate:
    cd cmd/dkcp && go generate ./...

# Build the command-line tool into bin/.
build:
    cd cmd/dkcp && go build -o ../../bin/dkcp .
