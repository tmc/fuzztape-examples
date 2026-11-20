# C coverage experiment

This is a version-pinned experiment, not a Fuzztape or Go API. It is not the
way to get combined C and Go coverage feedback today — building with
`-d=libfuzzer` and letting libFuzzer consume both languages' counters already
does that on a released toolchain. What this experiment asks is whether native
`go test -fuzz` can consume foreign coverage while keeping its own driver,
corpus, minimizer, and Go-side oracle. See
[design/EXTERNAL_C_COVERAGE.md](design/EXTERNAL_C_COVERAGE.md) for the
comparison and its measured prototype.

The C target is
an unmodified synchronous state machine. Fuzztape decodes each fuzz input into
operations; only C sees the branch values. Clang's `trace-pc-guard` callbacks
increment fixed, never-zero `uint8` buckets entirely in C. They make no
per-edge call into Go. Guard IDs are sequential, so a bucket is a direct
index, and a build with fewer guards than buckets has no collisions at all;
`recorder_metrics` in the manifest reports the guard count for the exact
build, which is what makes that claim checkable.

`gooverlay/internal/fuzz` is copied from Go commit `2ba7d6096c` and changes
only `coverage.go` and `fuzz.go`. The overlay calls the C reset/snapshot once
per input, making the vector `[Go counters | bucketized C counters]`.

Run `scripts/make-overlay.sh` with a Go whose `internal/fuzz` sources match the
pinned hashes; it rejects every other base. That does not require rebuilding Go
from source: released `go1.27rc3` matches and has been verified end to end. Then run `go test` with the
generated `-overlay` and `-tags=ccoveroverlay`. An unoverlaid tagged build is
expected to fail its `internal/fuzz.RegisterExternalCoverage` link.

## Reproduce an evidence package

Build the pinned Go command first, then run this from the repository root:

```sh
CCOVER_PINNED_GO=$HOME/tmp/ftusageexample-go-2ba7d609/bin/go \
  CCOVER_RUN_DIR=$HOME/tmp/ftusageexample/ccoverexample/run-$(date +%Y%m%d-%H%M%S) \
  ccoverexample/scripts/run-matrix.sh
```

The command copies only `ccoverexample` into fresh directories and writes its
overlay, archives, caches, binaries, logs, and `manifest.txt` under
`CCOVER_RUN_DIR`. It runs deterministic recorder/overlay tests, recorder
metrics, overlay-drift rejection, binary-size measurements, a seed-determinism
check, one no-C-feedback and one complete-feedback arm per seed, the two other
provider controls, branch removal, and replay when a complete arm retains a
canary.

Arms are paired by mutator seed: `internal/fuzz` honors `GODEBUG=fuzzseed=N`,
so a Go-only and a complete arm at the same seed draw from the same mutation
stream. That is not a reproducible run. Measured on this host, two identical
seeded runs still retain different corpora, because the coordinator gives each
work unit a 100ms wall-clock slice. The manifest's `seed_determinism` line
reports that directly instead of assuming it either way; see
[EVIDENCE.md](EVIDENCE.md). Budgets are in executions (`200000x`), not
seconds, because the arms differ in throughput by several times over.

Every arm starts from the seed corpus alone: the runner clears
`GOCACHE/fuzz` between arms, since `go test -fuzz` caches its generated corpus
there and would otherwise hand each arm the inputs found by the arms before it.

Each arm also reports a **ladder height** — the deepest C-only state reached
by any input it retained. Canary discovery is one rare bit per arm; ladder
height is graded, so arms that find nothing are still comparable.

Read the emitted manifest as the authoritative result of a run; `EVIDENCE.md`
records only the method and the status of historical runs.

Run `scripts/test-local.sh` for the deterministic tests, including:

- `TestMachine` (`machine_test.go`): 2,000 biased cases driving both the C target and the Go reference model via `model.Pair` over `(phase, depth)`, plus `TestDifferentialWrongAnswerCanary` compiling `csource/target.c` with `-DCCOVER_PHASE_BUG` and `TestRevokedCommitCanary` arming the `CCOVER_CANARY=1` oracle. Default `go test -fuzz=FuzzMachine` runs without `CCOVER_CANARY=1` so it does not poison `testdata/fuzz/FuzzMachine/`.
- `TestBudgetMachineBalanced` and `TestBudgetLeakCanary` (`budget_test.go`): separate `acquire` and `release` (`fuzztape.OpOver`) operations verified by `budget.Ledger` and `budget.Alloc`, with a C-side error-path leak mutant (`-DCCOVER_HANDLE_LEAK`) and `FuzzHandleBudget`.
- `regression_test.go`: unedited `fuzztape/trace.File` output checked by `TestTraceReproMatchesRegressionFile`.

A bare `go test ./...` fails at link with undefined `ccover_machine_*` symbols, because
the C target is compiled outside the Go package and reaches the link through `CGO_LDFLAGS`.

Design notes:

- [Fuzzing C libraries with fuzztape](../docs/fuzzing-c-libraries.md)
- [External C coverage feedback](design/EXTERNAL_C_COVERAGE.md)
- [dSYM-backed dylib attribution](design/DYLIB_DSYM_ATTRIBUTION.md)
