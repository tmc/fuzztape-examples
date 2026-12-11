---
title: combined-libfuzzer — Go + C
description: Fuzz a stateful C machine from Go with combined Go and C coverage feedback under libFuzzer using stock Go (-d=libfuzzer) and LLVM clang (Arrangement C).
---

| Tier | OS | Toolchain | ASan/UBSan | Bare `go test`? |
| --- | --- | --- | --- | --- |
| Practical (Arrangement C) | macOS / Linux | Stock Go (`go1.27.0`, `-d=libfuzzer`) + LLVM `clang` (with libFuzzer runtime) | Optional (C side; default `-fsanitize=fuzzer`) | Yes (`go test -race ./...`) |

This example fuzzes a buggy C state machine from a Go harness with
coverage feedback from **both** languages, using only a released Go
toolchain and an LLVM clang. No modified toolchain, no source overlay.

```sh
make fuzz
```

That command "fails": the harness panics, libFuzzer exits non-zero, and
the crashing input lands in `build/crash-*`. That failure is the example
succeeding.

## Contract

`c/machine.c` is an ordinary C state machine with five phases. Input 1
opens (phase 0 to 1), 2 authenticates (1 to 2), 3 stages a privileged
write (2 to 3), 1 revokes the capability after staging (3 to 4), and 0
resets from any phase. Any other input leaves the phase alone. The
invariant: a write must never commit after its capability was revoked.

The planted bug: in phase 4, input 2 commits anyway. Reaching it takes the
exact transition sequence 1, 2, 3, 1, 2, and every intermediate phase
lives in C, so a fuzzer that cannot see C branches has no signal to keep
the prefixes.

## Machines

`harness.go` builds two [fuzztape](https://github.com/tmc/fuzztape)
machines from one op, `step`, which draws an input byte and records it
with `fuzztape.NewRecordedOp`. Both check the invariant after every step.

- `fuzzMachine` drives only the C machine. It is what libFuzzer runs:
  `LLVMFuzzerTestOneInput` calls `fuzzMachine.Exec` and panics on a
  failure. It holds no Go copy of the phase, so libFuzzer can learn the
  phases only from C coverage.
- `diffMachine` also steps `refModel`, a Go reference for the
  transitions, through `model.Pair`, and fails if the phases differ. It
  runs only under `go test`: in the fuzzer, the model's branches would
  hand libFuzzer the phases as Go coverage and the example would no
  longer show anything about C.

Each step is one op-selector byte, `IntN(1)`, which is 0 whatever it
reads, then the input byte. A selector of 4 or more also reads a uint64,
so a step is two bytes only while selectors stay in 0..3. The layout and
`MaxOps` of 8 match [../ccoverexample](../ccoverexample/README.md)'s machine, so
`testdata/crash-canary`, `00 01 00 02 00 03 00 01 00 02`, means steps
1, 2, 3, 1, 2 under both engines.

## How the coverage is combined

Three mechanisms, one per build step:

1. **The Go compiler has a libFuzzer mode.** Built with
   `-gcflags=all=-d=libfuzzer`, Go code carries libFuzzer-compatible
   inline 8-bit counters and comparison hooks — the same
   instrumentation `go test -fuzz` uses internally. The hook
   implementations in the runtime are behind the `libfuzzer` build
   tag, so `-tags=libfuzzer` is also required; without it the build
   fails at link with `undefined builtin "runtime.libfuzzerTraceConstCmp8"`.
   Adding `libfuzzer_carchive` excludes `machine_cgo.go` so `build/harness.a`
   contains no uninstrumented copy of `c/machine.c`. `-buildmode=c-archive`
   turns the harness into a C library exporting `LLVMFuzzerTestOneInput`:

   ```sh
   go build -tags=libfuzzer,libfuzzer_carchive \
   	-gcflags=all=-d=libfuzzer \
   	-buildmode=c-archive -o build/harness.a .
   ```

2. **Clang instruments the C the same way.** `-fsanitize=fuzzer`
   compiles `c/machine.c` with the identical counter ABI and links
   libFuzzer's runtime, which supplies `main`:

   ```sh
   clang -O1 -g -fsanitize=fuzzer -Ic c/machine.c build/harness.a \
   	-o build/fuzz-machine
   ```

3. **At startup each side registers its counters** with the one
   engine via `__sanitizer_cov_8bit_counters_init`. libFuzzer then
   retains any input that makes progress in either language.

   `go1.27.0`, `fuzztape v0.4.0` (`make verify`):

   ```text
   INFO: Loaded 2 modules   (6002 inline 8-bit counters): 21 [0x104654000, 0x104654015), 5981 [0x10668ccd0, 0x10668e42d),
   ```

   21 counters are the C machine; the rest are the Go harness, fuzztape,
   and the runtime. `make verify` asserts this line. The harness also
   exports `LLVMFuzzerInitialize` to force the Go runtime (which
   bootstraps asynchronously in c-archive mode) to finish starting
   before libFuzzer begins; without that barrier the registration races
   the banner, though counters register and guide fuzzing either way.

<Accordion title="Historical v0.3.0 notes">

Historical `go1.27.0`, `fuzztape v0.3.0` (`make verify`):

```text
INFO: Loaded 2 modules   (5909 inline 8-bit counters): 21 [...], 5888 [...]
```

</Accordion>

## What fuzzing finds

A real `make fuzz` run ends:

```text
panic: C machine committed a privileged write after revocation
==71347== ERROR: libFuzzer: deadly signal
artifact_prefix='build/'; Test unit written to build/crash-597b9764075a0f4c22823fbd3588cffe8fbc8bbf
```

Replay a crash with `build/fuzz-machine build/crash-<hash>`, or decode it
in Go:

```text
$ go test -run TestCrashFile -crash build/crash-597b9764075a0f4c22823fbd3588cffe8fbc8bbf
--- FAIL: TestCrashFile (0.00s)
    harness_test.go:178: 0201030201037f037b030c040404040404040404040430020201010102020104040401040404010101 decodes to steps [1 2 3 4 1 1 2]
    harness_test.go:180: check after op 6: C machine committed a privileged write after revocation
```

That crash is 41 bytes, and its steps include ones that change nothing
(4 in phase 3, a second 1 in phase 4). libFuzzer's minimizer reduces it to
the 10-byte minimum, steps 1, 2, 3, 1, 2:

```text
$ build/fuzz-machine -minimize_crash=1 -runs=20000 -exact_artifact_path=build/minimized \
	build/crash-597b9764075a0f4c22823fbd3588cffe8fbc8bbf
CRASH_MIN: failed to minimize beyond build/minimized (10 bytes), exiting
$ go test -run TestCrashFile -crash build/minimized
    harness_test.go:178: 02010302010301010102 decodes to steps [1 2 3 1 2]
```

The minimized tape keeps nonzero selector bytes; any of 0..3 decodes to
the same step. `testdata/crash-canary` is the same sequence with zero
selectors.

Speed, on an Apple M4 Max running other jobs at the same time: 20 runs
with `-seed=1` to `20` all crashed, after 6,619 to 91,520 executions
(median about 39,000) and 0.9 to 10.3 seconds (median about 3).

`make control` is the experiment without C coverage: it links
`c/machine.c` without `-fsanitize=fuzzer`, so libFuzzer loads only the
Go module, and fuzzes for 60 seconds. In five runs it found nothing,
after 0.4 to 2.2 million executions each.

## Tests

`go test -race ./...` runs:

- `TestDecode`: table-driven tapes through `fuzzMachine.Exec`, asserting
  the recorded steps and the final C phase, including selectors 0..3,
  a wide selector, a truncated tape, and the `MaxOps` bound;
- `TestModel`: 5,000 tapes drawn from bytes 0..3, which reach every
  phase, through both machines; the C and the model must agree on every
  phase, and the two machines on every record and failure. It requires
  at least one tape to hit the bug, so the test cannot silently stop
  reaching phase 4;
- `TestDiffMachine`: `diffMachine.Run` over 500 uniformly random tapes,
  which rarely get past phase 1 and never find the bug. That is the
  point of the example, not a gap in the test;
- `TestCrashCanary`: `testdata/crash-canary` must fail both machines
  in the check after op 4 with steps 1, 2, 3, 1, 2, make
  `LLVMFuzzerTestOneInput` panic with the oracle's message, and pass when
  one step shorter. It then rebuilds the test binary with
  `-DCOMBINED_DISABLE_REVOKED_COMMIT`, which removes the bug, and
  requires the canary to pass there and end in phase 4;
- `Example`: the canary's decoded steps and failure.

## Requirements

- A released Go toolchain (nothing pinned; `-d=libfuzzer` and the
  `libfuzzer` tag are undocumented internals but are what OSS-Fuzz
  builds on).
- A clang whose runtime includes libFuzzer. Apple's Xcode clang
  ships without `libclang_rt.fuzzer_osx.a` and cannot do the final
  link; the Makefile prefers `$(brew --prefix llvm)/bin/clang` and
  accepts `make CLANG=/path/to/clang`. `make check` needs only the
  compiler, not the runtime.

## Limits and trade-offs

- `go test` does not find the bug; libFuzzer does. Nothing in `go test`
  shows that C coverage is what finds it; the control run above does.
- `fuzzMachine.Exec` runs the same decoder as `Machine.Run` and
  `Machine.Fuzz`, at a cost: fuzztape's own code is instrumented too, and
  its branches add coverage features that say nothing about the C
  machine. A hand-written loop over the tape, used before fuzztape
  v0.3.0 added `Exec`, found the bug in about a third as many
  executions (median about 14,000 in 20 runs, about 2 seconds), but had
  to be kept in step with fuzztape's decoder by hand.
- This arrangement gives up the native `go test -fuzz` UX: there is no
  `testing.F`, no typed `f.Fuzz` arguments, and no `testdata/fuzz`
  corpus management — the entry point is a raw `LLVMFuzzerTestOneInput`
  and corpus and crash handling are libFuzzer's. The sibling
  [../ccoverexample](../ccoverexample/README.md) explores the other direction:
  keeping the native Go fuzzer and feeding it C counters, which today
  requires overlaying two files of `internal/fuzz` on a pinned toolchain.
  See [../docs/fuzzing-c-libraries.md](../docs/fuzzing-c-libraries.md)
  for how the arrangements compare.
