#!/bin/sh
set -eu

root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
go_tool=${CCOVER_PINNED_GO:-${GOEXPERIMENT_TOOLCHAIN:-}}
[ -n "$go_tool" ] || { echo "set CCOVER_PINNED_GO to the rebuilt pinned go command" >&2; exit 2; }
goroot=$($go_tool env GOROOT)
out=${CCOVER_OVERLAY_OUT:-$HOME/tmp/ftusageexample/ccoverexample-overlay.json}

mkdir -p "$(dirname "$out")"

coverage_hash=e0791d9f4a351b4b62b9b5cf7774f15a71e28d9fa4ff4edd9869543de0fecdf5
fuzz_hash=db5a9c6f3b26220eb9fb1c144caf012a555c6adef785cb9d185426e508d9d2aa
actual_coverage=$(shasum -a 256 "$goroot/src/internal/fuzz/coverage.go" | awk '{print $1}')
actual_fuzz=$(shasum -a 256 "$goroot/src/internal/fuzz/fuzz.go" | awk '{print $1}')
if [ "$actual_coverage" != "$coverage_hash" ] || [ "$actual_fuzz" != "$fuzz_hash" ]; then
	echo "ccover overlay setup-error: internal/fuzz base hash mismatch" >&2
	exit 2
fi

cat >"$out" <<EOF
{"Replace":{"$goroot/src/internal/fuzz/coverage.go":"$root/gooverlay/internal/fuzz/coverage.go","$goroot/src/internal/fuzz/fuzz.go":"$root/gooverlay/internal/fuzz/fuzz.go"}}
EOF
printf '%s\n' "$out"
