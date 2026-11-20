#!/bin/sh
set -eu
root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
mkdir -p "$HOME/tmp/ftusageexample"
logs=$(mktemp -d "$HOME/tmp/ftusageexample/swiftcover-controls.XXXXXX")
printf 'control logs: %s\n' "$logs"

"$root/scripts/test-local.sh" > "$logs/edges.log" 2>&1

SWIFTCOVER_MODE=profile "$root/scripts/test-local.sh" > "$logs/profile.log" 2>&1
grep -q '^shallow: phase=0$' "$logs/profile.log"
grep -q '^deep: phase=4$' "$logs/profile.log"

if SWIFTCOVER_MODE=none "$root/scripts/test-local.sh" -count=1 -run=TestCoverage ./internal/swiftcover > "$logs/none.log" 2>&1; then
    echo 'FAIL: uninstrumented target passed coverage check' >&2
    exit 1
fi
grep -q 'guard count = 0' "$logs/none.log"

profile=$(sed -n 's/^artifacts: //p' "$logs/profile.log")

# Negative control 1: identical reports must not pass the native novelty check.
mkdir "$logs/identical"
cp "$profile/shallow.json" "$logs/identical/shallow.json"
cp "$profile/shallow.json" "$logs/identical/deep.json"
if python3 "$root/scripts/check-profiles.py" "$logs/identical" > "$logs/identical.log" 2>&1; then
    echo 'FAIL: identical profiles passed novelty check' >&2
    exit 1
fi
grep -q 'deep replay added no Swift source regions' "$logs/identical.log"

# Negative control 2: mismatched source region identities must fail.
mkdir "$logs/mismatch"
cp "$profile/shallow.json" "$logs/mismatch/shallow.json"
python3 - "$profile/deep.json" "$logs/mismatch/deep.json" <<'PY'
import json, pathlib, sys
data = json.loads(pathlib.Path(sys.argv[1]).read_text())
mutated = False
for unit in data["data"]:
    for fn in unit["functions"]:
        if fn["regions"]:
            fn["regions"][0][0] += 100
            mutated = True
            break
    if mutated:
        break
assert mutated, "expected at least one region to mutate"
pathlib.Path(sys.argv[2]).write_text(json.dumps(data))
PY
if python3 "$root/scripts/check-profiles.py" "$logs/mismatch" > "$logs/mismatch.log" 2>&1; then
    echo 'FAIL: mismatched region identities passed profile check' >&2
    exit 1
fi
grep -q 'source region identities differ' "$logs/mismatch.log"

# Negative control 3: reports missing Swift source regions must fail as UNMEASURED.
mkdir "$logs/missing-swift"
python3 - "$profile/shallow.json" "$logs/missing-swift/shallow.json" "$profile/deep.json" "$logs/missing-swift/deep.json" <<'PY'
import json, pathlib, sys
for src, dst in ((sys.argv[1], sys.argv[2]), (sys.argv[3], sys.argv[4])):
    data = json.loads(pathlib.Path(src).read_text())
    for unit in data["data"]:
        unit["files"] = []
        unit["functions"] = []
    pathlib.Path(dst).write_text(json.dumps(data))
PY
if python3 "$root/scripts/check-profiles.py" "$logs/missing-swift" > "$logs/missing-swift.log" 2>&1; then
    echo 'FAIL: missing Swift regions passed profile check' >&2
    exit 1
fi
grep -q 'UNMEASURED: no Swift source regions' "$logs/missing-swift.log"

if [ -n "${SWIFTCOVER_GO:-}" ]; then
    # Verify SWIFTCOVER_ZERO=0 keeps real coverage enabled.
    SWIFTCOVER_OVERLAY=1 SWIFTCOVER_ZERO=0 "$root/scripts/test-local.sh" -count=1 -v ./internal/swiftcover > "$logs/overlay.log" 2>&1
    grep -q 'zeroCoverage=false' "$logs/overlay.log"

    # Verify SWIFTCOVER_ZERO=1 selects the zero-coverage control provider.
    SWIFTCOVER_OVERLAY=1 SWIFTCOVER_ZERO=1 "$root/scripts/test-local.sh" -count=1 -v ./internal/swiftcover > "$logs/zero.log" 2>&1
    grep -q 'zeroCoverage=true' "$logs/zero.log"

    if "$root/scripts/test-local.sh" -tags=swiftcoveroverlay -run=TestProvider ./internal/swiftcover > "$logs/no-overlay.log" 2>&1; then
        echo 'FAIL: provider linked without overlay' >&2
        exit 1
    fi
    grep -q 'internal/fuzz.RegisterExternalCoverage' "$logs/no-overlay.log"
    printf 'PASS (full, including overlay controls): positive runs and expected control failures; logs in %s\n' "$logs"
else
    printf 'PASS (partial; overlay controls skipped because SWIFTCOVER_GO is unset): positive runs and expected control failures; logs in %s\n' "$logs"
fi
