---
title: "Design: External C Coverage"
description: Design note for importing synchronous C sanitizer coverage counters into Go's native go test -fuzz loop via a minimal internal/fuzz overlay.
---

Status: demonstrated on the pinned toolchain described in
[EVIDENCE.md](../EVIDENCE.md). The authoritative result of any run is its
manifest, not this document.

## Problem

Fuzztape supplies one `[]byte` to a state-machine test. When meaningful branch
decisions occur only inside synchronous C code, Go-only fuzz coverage cannot
distinguish inputs that progress through deeper C states. We need a fast,
per-input C signal without changing the target C source or making a C-to-Go
call for every edge.

## Existing facts

The current recorder assigns a sequential nonzero ID to each sanitizer guard
and masks that ID into a fixed byte array. Its increment wraps 255 to 1, preserving the
never-zero property. The reset and snapshot functions are marked
`no_sanitize("coverage")`; they clear and copy the entire array in C
([recorder.c](https://github.com/tmc/fuzztape-examples/blob/main/ccoverexample/internal/ccover/recorder.c)).

The Go bridge separates target-state reset (`ResetMachine`) from C counter reset
(`ResetCoverage`) and exposes a size-checked raw snapshot ([bridge.go](https://github.com/tmc/fuzztape-examples/blob/main/ccoverexample/internal/ccover/bridge.go)).
The overlay appends the external bytes after Go's counter bytes, then applies Go's
existing power-of-two bucketization to the C suffix
([coverage.go](https://github.com/tmc/fuzztape-examples/blob/main/ccoverexample/gooverlay/internal/fuzz/coverage.go)). The coordinator uses
the resulting `coverageSize`, rather than the linker-owned Go counter section
length ([fuzz.go](https://github.com/tmc/fuzztape-examples/blob/main/ccoverexample/gooverlay/internal/fuzz/fuzz.go)).

The deterministic tests prove recorder reset, counter/state reset decoupling,
snapshot-size rejection, deterministic replay, a disabled-reset contamination
control, and monotonic handle allocation ([bridge_test.go](https://github.com/tmc/fuzztape-examples/blob/main/ccoverexample/internal/ccover/bridge_test.go)),
plus model-based differential testing with C mutants ([machine_test.go](https://github.com/tmc/fuzztape-examples/blob/main/ccoverexample/machine_test.go)),
resource-budget leak detection ([budget_test.go](https://github.com/tmc/fuzztape-examples/blob/main/ccoverexample/budget_test.go)),
corpus ladder measurement ([ladder_test.go](https://github.com/tmc/fuzztape-examples/blob/main/ccoverexample/ladder_test.go)), and
generated trace replay ([regression_test.go](https://github.com/tmc/fuzztape-examples/blob/main/ccoverexample/regression_test.go)).
They do not by themselves prove the overlaid native-fuzz lifecycle; `scripts/run-matrix.sh` does.

## Feedback contract

For one input, the system has this fixed ordering:

1. Reset target state and C counters.
2. Run the Fuzztape-decoded operation sequence.
3. Copy raw C counters once into the external suffix.
4. Bucketize the complete `[Go | C]` vector and compare it with the fuzz
   coordinator's mask.

The target and recorder must be quiescent between steps 2 and 3. The current
implementation is therefore limited to synchronous, single-caller targets.
Adding native target threads requires an explicit synchronization and counter
atomicity design; it is out of scope here.

The feedback vector is bounded, and lossy only above its bound. Guard IDs are
assigned sequentially from 1, so the bucket index is the ID masked to the
bucket count: distinct guards collide only in a build with more guards than
buckets. A collision can hide novelty but cannot fabricate execution of a C
branch. Reports must publish guard count, bucket count, occupied buckets, and
the resulting collision count for the exact build; a build above the bound
cannot be reported as collision-free.

## Responsibilities

| Component | Required responsibility | Must not do |
|---|---|---|
| Instrumented C target | Emit sanitizer guard calls | Know about Go or covutil |
| C recorder | Assign IDs; increment/reset/snapshot counters | Call Go on an edge |
| Go coverage provider | Reset and snapshot once per input | Retain the caller's buffer |
| `internal/fuzz` overlay | Concatenate and bucketize vectors | Change the worker protocol |
| Reporting exporter | Interpret retained C identities | Participate in fuzz feedback |

## Identity and fail-closed rules

Every result must carry a build identity: source-tree digest, compiler version,
full compiler command, architecture, counter bucket count, guard count, and
the Go overlay base hashes. The current overlay generator already rejects a
selected GOROOT whose two replaced source hashes differ from its pinned values
([make-overlay.sh](https://github.com/tmc/fuzztape-examples/blob/main/ccoverexample/scripts/make-overlay.sh)).

A mismatched target archive, recorder, or source-map sidecar is a setup error.
It must not be merged into an existing corpus report or silently reused for
feedback attribution.

## Relationship to Go's libFuzzer mode

Combined C and Go coverage feedback is not itself novel, and this experiment
should not be read as claiming it is. Go already compiles with
`-d=libfuzzer` (`cmd/go/internal/work/init.go`, `fuzzInstrumentFlags`), which
places Go's 8-bit counters in the `__sancov_cntrs` section and registers them
through `__sanitizer_cov_8bit_counters_init` (`runtime/libfuzzer.go`) — the
same entry point a clang-instrumented C object uses. A binary linked against
libFuzzer therefore gets one engine consuming both languages' counters, plus
`trace_cmp` value profiling for Go, which this recorder does not provide at
all. For a user who needs combined feedback in production today, that is the
supported answer.

What is different here is which engine owns the loop. In libFuzzer mode the
driver is `LLVMFuzzerTestOneInput`, so the Go side is a callee: `go test
-fuzz`, `testing.F`, the `testdata/fuzz` corpus, Go's minimizer, and a Go test
failure as the oracle are not in play. This experiment keeps native `go test
-fuzz` as the driver and imports foreign coverage into it, which preserves the
op-sequence failure report and the ordinary replay workflow. The trade is a
weaker signal — edge counters only, no comparison hooks — in exchange for
staying inside the Go test harness.

That route was prototyped on this host, outside this repository, against the
same `target.c` and the same planted bug, using the released toolchain:

```sh
go build -tags=libfuzzer -buildmode=c-archive -gcflags=all=-d=libfuzzer -o libproto.a .
clang -c -O2 -fsanitize=fuzzer-no-link -I. target.c -o target.o
clang -fsanitize=fuzzer target.o libproto.a -o proto-fuzz
```

The `-tags=libfuzzer` build tag is required as well as the gcflag: the gcflag
instruments the code, but the runtime's hook implementations are behind that
tag, and the link fails without it. libFuzzer then reports
`Loaded 2 modules (240 inline 8-bit counters): 18 [...], 222 [...]` — the C
target and the Go side as two separately registered counter regions — and
finds the C-only revoked-commit bug within a 60s budget, writing a crash
artifact that replays to the same panic.

Two consequences for this experiment. First, no overlay is needed for combined
feedback as such, and this repository must not claim otherwise. Second, the
two counter regions register with libFuzzer independently and sit far apart in
the address space, so they are not one contiguous span; native `go test -fuzz`
reading `internal/fuzz._counters.._ecounters` would not pick up the C region
by accident, whatever coverage flags the C object is built with. The seam this
experiment adds is what makes the C region visible to the native engine.

The prototype's own costs are real: Apple's Xcode clang cannot perform the
final link, because its `libclang_rt.fuzzer_osx.a` is absent, so a separate
LLVM is required on macOS; and `-d=libfuzzer` with the `libfuzzer` build tag
are undocumented internals — unsupported but stable in practice, being what
OSS-Fuzz builds on, against this overlay's unsupported and pinned to one
commit.

## Relationship to covutil

`covutil` can be a reporting sink after an input has finished. Its current
`synthetic.BasicTracker` accepts an artifact/location hit and generates a pod;
it is not a per-edge native fuzzing API (observed in `covutil/synthetic/tracker.go`,
lines 115-224). Its published toolkit design also describes non-Go data as
stored coverage pods, not as an in-process fuzzer callback (observed in
`covutil/design/toolkit-overview.md`, lines 11-23).

Therefore the split is deliberate:

```text
C guard IDs -> fixed C counters -> [Go | C] vector -> fuzz retention
                                           \
                                            -> sidecar mapping -> covutil pod
```

The pod path is diagnostic only. It must never replace the fixed C byte vector
in the hot loop.

## Required evidence before calling this supported

- Four control arms on a rebuilt, pinned Go toolchain.
- Retained C-only corpus input and Go minimization that preserves its required
  C path while removing an irrelevant suffix.
- Replay equality for both raw C snapshot and reported source locations.
- A mutation that disables reset and is detected.
- A source-map identity mismatch rejected before reporting.
- Measured throughput and binary-size deltas for the complete arm.

## Planted C-only authorization canary

The demonstration target includes a deliberately planted bug: a staged
privileged write may commit after the capability is revoked. Its C-only path
requires five Fuzztape operations with the values `1`, `2`, `3`, `1`, and `2`;
operation selectors are separate tape bytes. The Go oracle is armed by
`CCOVER_CANARY=1` (so default `go test -fuzz=FuzzMachine` runs without
poisoning `testdata/fuzz/FuzzMachine/`) and fails only after the final C
transition. `TestRevokedCommitCanary` proves that the oracle detects the known
replay input in a child process.

The seed opens the transaction but does not authenticate, stage, revoke, or
commit. An accepted coverage experiment must show that only the complete
C-feedback arm retains the remaining progressive prefixes and eventually saves
the failing input. Until the full control matrix runs, the canary proves replay
and failure attribution, not discovery.

Compiling the target with `CCOVER_DISABLE_REVOKED_COMMIT` removes the final
bug transition without changing the Go oracle. It is the branch-removal
negative control for the coverage campaign.
