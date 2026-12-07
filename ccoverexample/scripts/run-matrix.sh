#!/bin/sh
# Run the C-coverage demonstration from clean copies of this subtree.
set -eu

root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
go_tool=${CCOVER_PINNED_GO:-${GOEXPERIMENT_TOOLCHAIN:-}}
[ -n "$go_tool" ] || { echo "set CCOVER_PINNED_GO to the rebuilt pinned go command" >&2; exit 2; }
if [ -n "${CCOVER_RUN_DIR:-}" ]; then
	out=$CCOVER_RUN_DIR
else
	out=$(mktemp -d "${TMPDIR:-/tmp}/ccoverexample-matrix-$(date +%Y%m%d-%H%M%S).XXXXXX")
fi

# Budget in executions, not wall-clock. Arms differ in throughput by up to 5x,
# so a seconds budget is not a comparable budget, and a seeded trial is only
# reproducible when the stopping point does not depend on machine timing.
fuzztime=${CCOVER_FUZZTIME:-200000x}
seeds=${CCOVER_SEEDS:-1 2 3}

for tool in clang ar rsync shasum; do
	command -v "$tool" >/dev/null 2>&1 || { echo "missing required tool: $tool" >&2; exit 2; }
done

# cgo passes CGO_LDFLAGS to both the compile and the link step, so the archive
# reaches the linker twice. Apple's ld warns about that, and the warning is
# noise in logs that are diffed between arms.
quiet=""
if [ "$(uname -s)" = Darwin ]; then
	quiet=" -Wl,-no_warn_duplicate_libraries"
fi

mkdir -p "$out"
manifest="$out/manifest.txt"
cache="$out/gocache"
mod=$(cd "$root" && GOWORK=off go list -m)
corpus="$cache/fuzz/$mod/FuzzMachine"

note() { printf '%s\n' "$*" | tee -a "$manifest"; }

# Each arm starts from the seed corpus alone. The build cache is shared for
# speed, but go test -fuzz keeps its generated corpus under GOCACHE/fuzz, so
# leaving it in place would let every arm inherit the inputs found by the arms
# before it.
reset_corpus() { rm -rf "$cache/fuzz"; }

record_status() {
	arm=$1 status=$2 log=$3
	if grep -q 'Failing input written to testdata/fuzz/FuzzMachine/' "$log"; then canary=yes; else canary=no; fi
	execs=$(grep -Eo 'execs: [0-9]+' "$log" | tail -n 1 | grep -Eo '[0-9]+' || true)
	interesting=$(grep -Eo 'new interesting: [0-9]+ \(total: [0-9]+\)' "$log" | tail -n 1 || true)
	note "arm=$arm status=$status canary=$canary execs=${execs:-unknown} ${interesting:-new interesting: unknown} log=$log"
}

build_target() {
	arm=$1 flags=$2 run=$3
	clang -c -O2 $flags -I"$run/internal/ccover" "$run/csource/target.c" -o "$out/$arm.o"
	ar rcs "$out/lib$arm.a" "$out/$arm.o"
}

# ladder_height replays every input the arm retained and reports the deepest
# C-only state any of them reached. Unlike the canary it yields a number for
# every arm, so arms that find nothing are still comparable.
ladder_height() {
	arm=$1
	run=$(cat "$out/$arm.run")
	[ -d "$corpus" ] || { note "ladder=$arm entries=0 max_phase=0 reason=no-generated-corpus"; return 0; }
	(cd "$run" && CGO_LDFLAGS="$out/lib$arm.a$quiet" GOWORK=off GOCACHE="$cache" CCOVER_CORPUS_DIR="$corpus" \
		"$go_tool" test -count=1 -v -run='^TestCorpusLadderHeight$' .) >"$out/ladder-$arm.log" 2>&1
	height=$(grep -Eo 'ladder entries=[0-9]+ max_phase=[0-9]+' "$out/ladder-$arm.log" | tail -n 1)
	note "ladder=$arm ${height:-unknown} log=$out/ladder-$arm.log"
}

run_arm() {
	arm=$1 flags=$2 tags=$3 use_overlay=$4 seed=$5
	run=$(mktemp -d "$out/$arm.XXXXXX")
	printf '%s\n' "$run" >"$out/$arm.run"
	rsync -a --exclude=.git "$root/" "$run/"
	build_target "$arm" "$flags" "$run"
	reset_corpus
	set +e
	if [ "$use_overlay" = yes ]; then
		(cd "$run" && CGO_LDFLAGS="$out/lib$arm.a$quiet" GOWORK=off GOCACHE="$cache" CCOVER_CANARY=1 GODEBUG="fuzzseed=$seed" \
			"$go_tool" test -overlay="$overlay" -tags="$tags" -run='^$' -fuzz=FuzzMachine -fuzztime="$fuzztime" -parallel=1 .) >"$out/$arm.log" 2>&1
	else
		(cd "$run" && CGO_LDFLAGS="$out/lib$arm.a$quiet" GOWORK=off GOCACHE="$cache" CCOVER_CANARY=1 GODEBUG="fuzzseed=$seed" \
			"$go_tool" test -run='^$' -fuzz=FuzzMachine -fuzztime="$fuzztime" -parallel=1 .) >"$out/$arm.log" 2>&1
	fi
	status=$?
	set -e
	printf '%s\n' "$status" >"$out/$arm.status"
	record_status "$arm" "$status" "$out/$arm.log"
	ladder_height "$arm"
}

# The seeded-trial claim rests on GODEBUG=fuzzseed actually being honored by
# the pinned internal/fuzz. Two identical seeded runs of the same arm must
# reach the same execution count and retain the same corpus.
seed_determinism() {
	run_arm seedcheck-a '-fsanitize-coverage=trace-pc-guard' 'ccoveroverlay' yes 7
	a_execs=$(grep -Eo 'execs: [0-9]+' "$out/seedcheck-a.log" | tail -n 1)
	a_corpus=$(cat "$corpus"/* 2>/dev/null | shasum -a 256 | awk '{print $1}')
	run_arm seedcheck-b '-fsanitize-coverage=trace-pc-guard' 'ccoveroverlay' yes 7
	b_execs=$(grep -Eo 'execs: [0-9]+' "$out/seedcheck-b.log" | tail -n 1)
	b_corpus=$(cat "$corpus"/* 2>/dev/null | shasum -a 256 | awk '{print $1}')
	if [ "$a_execs" = "$b_execs" ] && [ "$a_corpus" = "$b_corpus" ]; then
		note "seed_determinism=honored seed=7 execs=$a_execs corpus_sha256=$a_corpus"
	else
		note "seed_determinism=NOT-honored seed=7 a=($a_execs $a_corpus) b=($b_execs $b_corpus)"
		note "seed_policy=trials-below-are-not-seed-pinned; treat every arm as an independent stochastic sample"
	fi
}

run_deterministic() {
	run=$(mktemp -d "$out/deterministic.XXXXXX")
	rsync -a --exclude=.git "$root/" "$run/"
	build_target deterministic '-fsanitize-coverage=trace-pc-guard' "$run"
	(cd "$run" && CGO_LDFLAGS="$out/libdeterministic.a$quiet" GOWORK=off GOCACHE="$cache" "$go_tool" test -count=1 -overlay="$overlay" -tags=ccoveroverlay ./...) >"$out/deterministic.log" 2>&1
	note "deterministic_tests=pass log=$out/deterministic.log"
}

recorder_metrics() {
	run=$(mktemp -d "$out/metrics.XXXXXX")
	rsync -a --exclude=.git "$root/" "$run/"
	build_target metrics '-fsanitize-coverage=trace-pc-guard' "$run"
	(cd "$run" && CGO_LDFLAGS="$out/libmetrics.a$quiet" GOWORK=off GOCACHE="$cache" "$go_tool" test -count=1 -v ./internal/ccover -run=TestRecorderMetrics) >"$out/metrics.log" 2>&1
	metrics=$(grep -Eo 'guards=[0-9]+ buckets=[0-9]+ occupied=[0-9]+ collisions=[0-9]+' "$out/metrics.log" | tail -n 1)
	note "recorder_metrics=${metrics:-unknown} log=$out/metrics.log"
}

replay_canary() {
	for arm in $(cat "$out/complete-arms" 2>/dev/null); do
		run=$(cat "$out/$arm.run")
		canary=$(find "$run/testdata/fuzz/FuzzMachine" -type f 2>/dev/null | head -n 1 || true)
		[ -n "$canary" ] || continue
		name=$(basename "$canary")
		set +e
		(cd "$run" && CGO_LDFLAGS="$out/lib$arm.a$quiet" GOWORK=off GOCACHE="$cache" CCOVER_CANARY=1 "$go_tool" test -overlay="$overlay" -tags=ccoveroverlay -run="^FuzzMachine/$name$" .) >"$out/replay-$arm.log" 2>&1
		status=$?
		set -e
		[ "$status" -ne 0 ] || { note "replay=$arm status=unexpected-pass input=$canary log=$out/replay-$arm.log"; return 1; }
		note "replay=$arm status=expected-canary-failure input=$canary log=$out/replay-$arm.log"
		return 0
	done
	note "replay=not-run reason=no-complete-provider-trial-retained-a-canary"
}

# Build a GOROOT fixture whose internal/fuzz sources deliberately differ from
# the pinned hashes, rather than depending on a second toolchain being
# installed at a fixed path.
drift_check() {
	fixture=$out/drift-goroot
	rm -rf "$fixture"
	mkdir -p "$fixture/src/internal/fuzz" "$fixture/bin"
	goroot=$($go_tool env GOROOT)
	for f in coverage.go fuzz.go; do
		cp "$goroot/src/internal/fuzz/$f" "$fixture/src/internal/fuzz/$f"
		printf '\n// drift fixture\n' >>"$fixture/src/internal/fuzz/$f"
	done
	printf '#!/bin/sh\n[ "$1 $2" = "env GOROOT" ] && { printf "%%s\\n" "%s"; exit 0; }\nexec %s "$@"\n' "$fixture" "$go_tool" >"$fixture/bin/go"
	chmod +x "$fixture/bin/go"
	set +e
	CCOVER_OVERLAY_OUT="$out/drift-overlay.json" CCOVER_PINNED_GO="$fixture/bin/go" "$root/scripts/make-overlay.sh" >"$out/overlay-drift.log" 2>&1
	status=$?
	set -e
	[ "$status" -eq 2 ] || { note "overlay_drift=unexpected-status-$status log=$out/overlay-drift.log"; return 1; }
	note "overlay_drift=expected-rejection log=$out/overlay-drift.log"
}

binary_sizes() {
	run=$(mktemp -d "$out/binary-size.XXXXXX")
	rsync -a --exclude=.git "$root/" "$run/"
	build_target binary-go-only '-fno-sanitize-coverage=trace-pc-guard' "$run"
	build_target binary-complete '-fsanitize-coverage=trace-pc-guard' "$run"
	(cd "$run" && CGO_LDFLAGS="$out/libbinary-go-only.a$quiet" GOWORK=off GOCACHE="$cache" "$go_tool" test -c -o "$out/go-only.test" .)
	(cd "$run" && CGO_LDFLAGS="$out/libbinary-complete.a$quiet" GOWORK=off GOCACHE="$cache" "$go_tool" test -c -overlay="$overlay" -tags=ccoveroverlay -o "$out/complete.test" .)
	base=$(wc -c <"$out/go-only.test" | tr -d ' ')
	complete=$(wc -c <"$out/complete.test" | tr -d ' ')
	note "binary_bytes_go_only=$base binary_bytes_complete=$complete delta=$((complete - base))"
}

: >"$manifest"
note "ccoverexample evidence manifest"
note "output=$out"
note "started=$(date -u +%Y-%m-%dT%H:%M:%SZ)"
note "go_command=$go_tool"
note "go_version=$($go_tool version)"
note "clang_version=$(clang --version | head -n 1)"
note "budget=$fuzztime parallel=1 seeds=$seeds"
overlay=$(CCOVER_OVERLAY_OUT="$out/overlay.json" CCOVER_PINNED_GO="$go_tool" "$root/scripts/make-overlay.sh")
note "overlay=$overlay"
run_deterministic
recorder_metrics
drift_check
binary_sizes
seed_determinism

# Paired arms: for each seed, a no-C-feedback control and a complete-feedback
# arm see the same mutation sequence and the same execution budget.
: >"$out/complete-arms"
for seed in $seeds; do
	run_arm "go-only-s$seed" '-fno-sanitize-coverage=trace-pc-guard' '' no "$seed"
	run_arm "complete-s$seed" '-fsanitize-coverage=trace-pc-guard' 'ccoveroverlay' yes "$seed"
	printf '%s\n' "complete-s$seed" >>"$out/complete-arms"
done

check_recorder_unregistered() {
	log="$out/recorder-unregistered.log"
	if ! grep -q 'gathering baseline coverage' "$log"; then
		note "recorder_unregistered_go_coverage=missing reason=no-baseline-coverage log=$log"
		return 1
	fi
	n=$(grep -Eo 'new interesting: [0-9]+' "$log" | tail -n 1 | awk '{print $3}' || true)
	if [ -z "$n" ] || [ "$n" -le 0 ]; then
		note "recorder_unregistered_go_coverage=inactive new_interesting=${n:-unknown} log=$log"
		return 1
	fi
	note "recorder_unregistered_go_coverage=active new_interesting=$n log=$log"
}

# Mechanism controls: C instrumented but its counters never reach the engine,
# reach it as constant zeros, or describe a target with the bug compiled out.
first_seed=$(printf '%s\n' $seeds | head -n 1)
run_arm recorder-unregistered '-fsanitize-coverage=trace-pc-guard' '' yes "$first_seed"
check_recorder_unregistered
run_arm provider-zeros '-fsanitize-coverage=trace-pc-guard' 'ccoveroverlay ccoverzero' yes "$first_seed"
run_arm branch-removed '-fsanitize-coverage=trace-pc-guard -DCCOVER_DISABLE_REVOKED_COMMIT' 'ccoveroverlay' yes "$first_seed"

replay_canary
note "finished=$(date -u +%Y-%m-%dT%H:%M:%SZ)"
note "interpretation=each arm starts from the seed corpus alone; compare paired same-seed arms by ladder height first and canary second"
printf 'manifest: %s\n' "$manifest"
