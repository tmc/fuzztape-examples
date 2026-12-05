#!/bin/sh
set -eu

# The C target lives outside the Go package, so a bare `go test ./...` fails
# at link with undefined ccover_machine_* symbols. This script compiles the
# target and puts the archive in CGO_LDFLAGS, which is how the tests are meant
# to be run locally.

# cgo passes CGO_LDFLAGS to both the compile and the link step, so the archive
# reaches the linker twice. Apple's ld warns about that; the warning is noise
# in arm logs that are diffed against each other.
ldflags_quiet() {
	if [ "$(uname -s)" = Darwin ]; then
		printf ' -Wl,-no_warn_duplicate_libraries'
	fi
	return 0
}

root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cd "$root"
export GOWORK=off
build=$(mktemp -d "${TMPDIR:-/tmp}/ccoverexample-build.XXXXXX")
trap 'rm -rf "$build"' EXIT HUP INT TERM
clang -c -O2 -fsanitize-coverage=trace-pc-guard \
	-Iinternal/ccover csource/target.c -o "$build/target.o"
ar rcs "$build/libccover-target.a" "$build/target.o"
export CGO_LDFLAGS="$build/libccover-target.a$(ldflags_quiet)"
go test -count=1 "$@" ./...
