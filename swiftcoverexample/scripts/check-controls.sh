#!/bin/sh
set -eu
root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
mkdir -p "$HOME/tmp/ftusageexample"
logs=$(mktemp -d "$HOME/tmp/ftusageexample/swiftcover-controls.XXXXXX")
printf 'control logs: %s\n' "$logs"
"$root/scripts/test-local.sh" > "$logs/edges.log" 2>&1
SWIFTCOVER_MODE=profile "$root/scripts/test-local.sh" > "$logs/profile.log" 2>&1
if SWIFTCOVER_MODE=none "$root/scripts/test-local.sh" -count=1 -run=TestCoverage ./internal/swiftcover > "$logs/none.log" 2>&1; then
    echo 'FAIL: uninstrumented target passed coverage check' >&2
    exit 1
fi
grep -q 'guard count = 0' "$logs/none.log"
# Identical reports must not pass the native novelty check.
profile=$(sed -n 's/^artifacts: //p' "$logs/profile.log")
mkdir "$logs/identical"
cp "$profile/shallow.json" "$logs/identical/shallow.json"
cp "$profile/shallow.json" "$logs/identical/deep.json"
if python3 "$root/scripts/check-profiles.py" "$logs/identical" > "$logs/identical.log" 2>&1; then
    echo 'FAIL: identical profiles passed novelty check' >&2
    exit 1
fi
grep -q 'deep replay added no Swift source regions' "$logs/identical.log"
if [ -n "${SWIFTCOVER_GO:-}" ]; then
    SWIFTCOVER_OVERLAY=1 "$root/scripts/test-local.sh" > "$logs/overlay.log" 2>&1
    SWIFTCOVER_OVERLAY=1 SWIFTCOVER_ZERO=1 "$root/scripts/test-local.sh" > "$logs/zero.log" 2>&1
    if "$root/scripts/test-local.sh" -tags=swiftcoveroverlay -run=TestProvider ./internal/swiftcover > "$logs/no-overlay.log" 2>&1; then
        echo 'FAIL: provider linked without overlay' >&2
        exit 1
    fi
    grep -q 'internal/fuzz.RegisterExternalCoverage' "$logs/no-overlay.log"
fi
printf 'PASS: positive runs and expected control failures; logs in %s\n' "$logs"
