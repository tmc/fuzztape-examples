---
title: ccoverexample (Prototype)
description: Research prototype feeding C sanitizer coverage into native go test -fuzz via a version-pinned internal/fuzz overlay, plus stock-Go cgo budget and differential tests.
---

<Warning>
This module is a **research prototype**, not a supported fuzztape or Go API. Live C coverage feedback requires a version-pinned Go `internal/fuzz` overlay (`scripts/make-overlay.sh`), and bare `go test` fails at link time because the C target is compiled externally — run `scripts/test-local.sh` for stock-Go tests or `scripts/run-matrix.sh` for the overlay experiment.
</Warning>

| Tier | OS | Toolchain | ASan/UBSan | Bare `go test`? |
| --- | --- | --- | --- | --- |
| Research / Upstream Prototype (Arrangement D) | macOS / Linux (`amd64`/`arm64`) | Stock Go (`go1.27.0`) for `scripts/test-local.sh`; hash-pinned `internal/fuzz` overlay (`go1.27.0`, `go1.27rc3`, or `2ba7d6096c`) for `scripts/run-matrix.sh` | No (Clang `trace-pc-guard` only) | No — links external `csource/target.c` via `CGO_LDFLAGS`; run `scripts/test-local.sh` |

This module is a **research / upstream prototype**, not a Fuzztape or Go API.
It is not the way to get combined C and Go coverage feedback today — building
with `-d=libfuzzer` and letting libFuzzer consume both languages' counters
already does that on a released toolchain (see
[../combined-libfuzzer](../combined-libfuzzer/README.md)).

The module contains two distinct surfaces:

1. **Stock-toolchain tests (`scripts/test-local.sh`)** — run on any released Go
   toolchain (`go1.27.0`, `fuzztape v0.4.0`, no overlay). These demonstrate
   practical C-boundary testing with `fuzztape`:
   - **`budget_test.go` (`budget.Ledger.Check`):** catches a planted C
     error-path handle leak (`-DCCOVER_HANDLE_LEAK`) on stock Go without any
     toolchain overlay.
   - **`machine_test.go` (`model.Pair` + `repro.File`):** differential testing
     against a Go reference model (`-DCCOVER_PHASE_BUG`) and standalone
     regression generation (`regression_test.go`).
2. **Pinned-overlay coverage experiment (`scripts/run-matrix.sh`)** — asks
   whether native `go test -fuzz` can consume foreign C coverage while keeping
   its own driver, corpus, minimizer, and Go-side oracle. See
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
from source: released `go1.27.0` matches both hashes (as did the historical
`go1.27rc3` and rebuilt `go1.28-devel_2ba7d6096c` runs). Then run `go test`
with the generated `-overlay` and `-tags=ccoveroverlay`. An unoverlaid tagged
build is expected to fail its `internal/fuzz.RegisterExternalCoverage` link.

## Stock-toolchain tests (no overlay required)

Run `scripts/test-local.sh` for the tests that need no pinned toolchain or
overlay. The script compiles `csource/target.c` into a temporary directory
under `${TMPDIR:-/tmp}` (cleaned up automatically on exit) and runs `go test`
with `CGO_LDFLAGS` pointing at the archive. They use `fuzztape v0.4.0`
(verified on `go1.27.0`) and assert on the structured `Machine.Exec` result
(each op's name and recorded argument, and the failure's `Phase*` and op
index), not on log text:

- `TestBudgetMachineBalanced` and `TestBudgetLeakCanary` (`budget_test.go`):
  `acquire` (flags drawn with the boundary-skewed `fuzztape.Uint8`) and
  `release` (`fuzztape.OpOver`), checked by `budget.Ledger.Check`,
  `budget.Alloc`, and a C-versus-Go handle count. The canary compiles a C
  error-path leak (`-DCCOVER_HANDLE_LEAK`), drops the count check so
  `budget.Ledger.Check` alone must find it, and requires that the shrunk
  sequence keeps the leaking `acquire(0xff)` and fails in `PhaseCleanup`.
  `TestHandleSeed` pins what `FuzzHandleBudget`'s seed decodes to.
- `TestMachine` (`machine_test.go`): 2,000 `Machine.Run` cases drive the C
  target and a Go reference model through `model.Pair`, comparing
  `(phase, depth)` after every step. Steps are built with
  `fuzztape.NewRecordedOp`, so each record carries the byte it fed to C.
- `TestDifferentialWrongAnswerCanary`: compiles `csource/target.c` with
  `-DCCOVER_PHASE_BUG` (the phase-2 transition stalls) and runs `Machine.Run`
  from random inputs in a child process whose working directory is a
  `t.TempDir`. The child replays the shrunk input Run saved there with
  `Exec` and hands the result back as JSON. The test requires that the
  shrunk sequence ends in the `step(3)` where C and the model disagree
  (`PhaseApply`).
- `TestRevokedCommitCanary`: replays two known tapes against the armed C-only
  oracle and checks the records, the failure (`PhaseCheck` after op 4) and the
  op boundaries. It tests the oracle and the tape layout, not discovery;
  reaching this bug from the seed is what the coverage matrix measures.
- `TestReproMatchesRegressionFile`: `regression_test.go` is unedited
  `fuzztape/repro.File` output for the cross-engine tape (regenerated from
  `trace.File` for `fuzztape v0.4.0`). If the test reports drift, regenerate
  the file from the `want` text it prints; do not edit it by hand.

## Reproduce an evidence package (pinned overlay)

Point `CCOVER_PINNED_GO` at a matching Go binary (such as released `go1.27.0`),
then run this from the repository root:

```sh
CCOVER_PINNED_GO="$(command -v go)" \
  CCOVER_RUN_DIR="${TMPDIR:-/tmp}/ccoverexample-run-$(date +%Y%m%d-%H%M%S)" \
  ccoverexample/scripts/run-matrix.sh
```

(If `CCOVER_RUN_DIR` is omitted, `run-matrix.sh` creates a fresh directory via
`mktemp -d` under `${TMPDIR:-/tmp}`.)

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

Default `go test -fuzz=FuzzMachine` runs without `CCOVER_CANARY=1`, so it
does not poison `testdata/fuzz/FuzzMachine/`.

### What the canaries shrink to

Shrinking keeps the failure it started from, so every shrunk canary input
still fails in the same phase, at the same call site. It does not always
reach the shortest sequence, so the canaries assert only what holds for
every run.

<Accordion title="Historical v0.3.0 notes">

Over 200 unseeded child runs each, measured with fuzztape v0.3.0:

| Canary | Shortest sequence | Runs that reached it |
| --- | --- | --- |
| phase-2 mutant | `step(1) step(2) step(3)` | 195 of 200 |
| handle leak | `acquire(0xff)` | 170 of 200 |

The other phase-2 runs kept one extra step, for example
`step(1) step(2) step(1) step(3)`. The other handle-leak runs kept zero-valued
ops around the leak, for example
`acquire(0xff) acquire(0x00) acquire(0x00) acquire(0x00) acquire(0x00)`.
That happens because shrinking zeroes bytes after it truncates, and does not
truncate again.

</Accordion>

### The step layout

`FuzzMachine` has one op, so each step is an `IntN(1)` selector followed by
one input byte. `IntN(1)` is always 0, but it still reads its byte. A
selector byte of 0..3 is that one byte; a selector of 4 or more reads eight
more. Every tape quoted here uses selectors in 0..3, so it is two bytes per
step. The cross-engine tape `00 01 00 02 00 03 00 01 00 02` decodes to
`step(1) step(2) step(3) step(1) step(2)`, with op boundaries
`[0 2 4 6 8 10]`. `TestRevokedCommitCanary` asserts this, and
`combined-libfuzzer` decodes the same layout.

A bare `go test ./...` fails at link with undefined `ccover_machine_*` symbols, because
the C target is compiled outside the Go package and reaches the link through `CGO_LDFLAGS`.

Design notes:

- [Fuzzing C libraries with fuzztape](../docs/fuzzing-c-libraries.md)
- [External C coverage feedback](design/EXTERNAL_C_COVERAGE.md)
- [dSYM-backed dylib attribution](design/DYLIB_DSYM_ATTRIBUTION.md)
