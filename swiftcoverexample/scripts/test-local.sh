#!/bin/sh
set -eu
root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cd "$root"
export GOWORK=off
mkdir -p "$HOME/tmp/ftusageexample"
build=$(mktemp -d "$HOME/tmp/ftusageexample/swiftcover.XXXXXX")
printf 'artifacts: %s\n' "$build"
export TMPDIR="$build"
go_tool=${SWIFTCOVER_GO:-go}
mode=${SWIFTCOVER_MODE:-edges}
case "$(uname -s)" in Darwin) ;; *) echo 'this example currently requires macOS' >&2; exit 2;; esac
swiftc --version > "$build/toolchain.txt"
clang --version >> "$build/toolchain.txt"
"$go_tool" version >> "$build/toolchain.txt"
clang -c "$root/../ccoverexample/internal/ccover/recorder.c" -o "$build/recorder.o"
case "$mode" in
edges|none)
    swiftc -parse-as-library -emit-ir -Onone swiftsource/target.swift -o "$build/target.ll"
    if [ "$mode" = edges ]; then
        clang -c -O0 -fsanitize-coverage=trace-pc-guard "$build/target.ll" -o "$build/target.o"
    else
        clang -c -O0 "$build/target.ll" -o "$build/target.o"
    fi
    clang -c swiftsource/profile.c -o "$build/profile.o"
    swiftc -emit-library "$build/target.o" "$build/recorder.o" "$build/profile.o" -o "$build/libswiftcover.dylib"
    ;;
profile)
    clang -c -DSWIFTCOVER_PROFILE swiftsource/profile.c -o "$build/profile.o"
    swiftc -parse-as-library -Onone -profile-generate -profile-coverage-mapping -emit-library \
        swiftsource/target.swift "$build/recorder.o" "$build/profile.o" -o "$build/libswiftcover.dylib"
    ;;
*) echo "unknown mode: $mode" >&2; exit 2;;
esac
export CGO_LDFLAGS="-L$build -lswiftcover -Wl,-rpath,$build -Wl,-no_warn_duplicate_libraries"
shasum -a 256 swiftsource/target.swift "$build/libswiftcover.dylib" > "$build/hashes.txt"
if [ "$mode" = profile ]; then
    "$go_tool" build -o "$build/replay" ./cmd/replay
    for arm in shallow deep; do
        input=09090909
        want_phase=0
        if [ "$arm" = deep ]; then
            input=81a650c3
            want_phase=4
        fi
        if ! got_phase=$(LLVM_PROFILE_FILE="$build/$arm.profraw" "$build/replay" "$input"); then
            echo "UNMEASURED: $arm replay or profile flush failed" >&2
            exit 1
        fi
        if [ "$got_phase" != "phase=$want_phase" ]; then
            echo "FAIL: $arm replay reported '$got_phase', want 'phase=$want_phase'" >&2
            exit 1
        fi
        printf '%s: %s\n' "$arm" "$got_phase"
        test -s "$build/$arm.profraw" || { echo "UNMEASURED: missing $arm profile" >&2; exit 1; }
        xcrun llvm-profdata merge -sparse "$build/$arm.profraw" -o "$build/$arm.profdata"
        xcrun llvm-cov export "$build/libswiftcover.dylib" -instr-profile="$build/$arm.profdata" > "$build/$arm.json"
        xcrun llvm-cov show "$build/libswiftcover.dylib" -instr-profile="$build/$arm.profdata" > "$build/$arm.txt"
    done
    python3 scripts/check-profiles.py "$build"
    exit
fi
if [ "$#" = 0 ]; then set -- -count=1 -v ./...; fi
if [ "${SWIFTCOVER_OVERLAY:-0}" = 1 ]; then
    export CCOVER_PINNED_GO="$go_tool" CCOVER_OVERLAY_OUT="$build/overlay.json"
    "$root/../ccoverexample/scripts/make-overlay.sh"
    tags=swiftcoveroverlay
    if [ "${SWIFTCOVER_ZERO:-0}" = 1 ]; then
        tags=swiftcoveroverlay,swiftcoverzero
    fi
    "$go_tool" test -overlay="$build/overlay.json" -tags="$tags" "$@"
else
    "$go_tool" test "$@"
fi
