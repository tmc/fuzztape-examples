#!/bin/sh
# Exercise the Markdown samples in fresh modules. Set FUZZTAPE_CORE to
# also check a local candidate, and GO_TEST_DRIVER to wrap go test.
set -eu
cd "$(dirname "$0")/.."
docs=$PWD/docs
tmp=$(mktemp -d)
cleanup() {
    if [ -d "$tmp/modules" ]; then
        chmod -R u+w "$tmp/modules"
    fi
    rm -rf "$tmp"
}
trap cleanup EXIT
export GOWORK=off GOFLAGS=
if [ "${CI:-}" = true ]; then
    # A release gate must work without a warm module cache or private access.
    export GOMODCACHE="$tmp/modules" GOAUTH=off GOENV=off
    export GOPROXY=https://proxy.golang.org GOPRIVATE= GONOPROXY=none
fi

block() {
    awk -v n="$2" -v lang="${3:-go}" '
        $0=="```" lang { i++; code=1; next }
        /^```$/ { code=0 }
        code && i==n { print; found=1 }
        END { if (!found) exit 1 }
    ' "$docs/$1.md"
}

setup() {
    mkdir "$tmp/$version-$1"
    cd "$tmp/$version-$1"
    go mod init "example.com/$1-demo"
    if [ "$version" = candidate ]; then
        go mod edit -replace="github.com/tmc/fuzztape=$core"
        go mod edit -require=github.com/tmc/fuzztape@v0.0.0
    else
        go get github.com/tmc/fuzztape@v0.4.0
        test "$(go list -m github.com/tmc/fuzztape)" = "github.com/tmc/fuzztape v0.4.0"
    fi
}

run() {
    "${GO_TEST_DRIVER:-go}" test -p 2 -count=1 -v -run "$1" -fuzztape.seed=1 >log 2>&1
}

expect() {
    grep -F -- "$1" log || { cat log; exit 1; }
}

check() {
    version=$1
    setup cache
    block quickstart 1 >cache_test.go
    if run '^TestCache$'; then
        echo "faulty cache passed" >&2
        exit 1
    fi
    expect 'key "a" evicted early at t=1'
    expect "shrunk failing input to $2 bytes:"
    file=testdata/fuzz/FuzzCache/$3
    test -s "$file"
    if run '^FuzzCache$'; then
        echo "saved case passed on faulty cache" >&2
        exit 1
    fi
    expect "FAIL: FuzzCache/$3"
    expect 'key "a" evicted early at t=1'
    expect 'op sequence (3 ops)'

    block quickstart 2 >guard
    sed '/delete(s.live, key)/{
        r guard
        d
    }' cache_test.go >fixed
    mv fixed cache_test.go
    run '^(TestCache|FuzzCache)$' || { cat log; exit 1; }
    expect "PASS: TestCache/seed/$3"
    expect "PASS: FuzzCache/$3"

    block ci 1 sh >step
    sed 's/^go test /"${GO_TEST_DRIVER:-go}" test -p 2 /' step >ci.sh
    bash ci.sh
    mv "$file" saved
    if bash ci.sh; then
        echo "CI accepted a missing seed" >&2
        exit 1
    fi

    setup set
    block cheat-sheet 1 >set_test.go
    run '^TestSet$' || { cat log; exit 1; }
    expect 'PASS: TestSet '
}

if [ -n "${FUZZTAPE_CORE:-}" ]; then
    core=$(cd "$FUZZTAPE_CORE" && pwd -P)
fi
grep -Fx 'go get github.com/tmc/fuzztape@v0.4.0' "$docs/quickstart.md"
check v0.4.0 48 fuzztape-9c935f3aa425611
if [ -n "${FUZZTAPE_CORE:-}" ]; then
    check candidate 7 fuzztape-d4ce9aa2142381c
fi
