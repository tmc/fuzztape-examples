---
title: Combine Go and C counters
description: "The C state machine must respect a change in state even when operations overlap in meaning."
---

The C state machine must respect a change in state even when operations overlap in meaning. The `combined-libfuzzer` test uses `Machine.Exec`.

## Run the test

From the [examples root](../docs/quickstart.md#use-the-examples-checkout) with cgo and a C compiler, run the following command.

```sh
(cd combined-libfuzzer && go test -count=1 -v . -run '^TestCrashCanary$')
```

Output excerpt from Go 1.26.3 on macOS arm64.

```text
--- PASS: TestCrashCanary (1.18s)
```

Keep the reference model in the Go tests. A second copy of the state transitions would give the fuzzer an extra coverage signal.

## Run with libFuzzer and the control

With LLVM `clang` (on macOS, install Homebrew `llvm` because Apple Xcode
`clang` omits `libclang_rt.fuzzer_osx.a`), run the `Makefile` targets from
`combined-libfuzzer/`:

```sh
cd combined-libfuzzer
make check    # compile Go c-archive with -d=libfuzzer + C syntax check
make verify   # confirm libFuzzer sees 2 instrumented modules (Go + C)
make fuzz     # fuzz with combined Go + C coverage (finds the canary)
make control  # control: C compiled without -fsanitize=fuzzer (Go only)
```

In `make control`, `c/machine.c` is compiled without `-fsanitize=fuzzer`, so
libFuzzer sees only Go coverage and runs out its 60-second budget without
finding the five-transition bug. In `make fuzz`, combined Go and C counters
guide the search to a crash artifact under `build/`.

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
- `TestDiffMachine`: `diffMachine.Run` checks 500 uniformly random tapes
  against the Go reference.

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
  corpus management; the entry point is a raw `LLVMFuzzerTestOneInput`
  and corpus and crash handling are libFuzzer's. The
  [C coverage prototype](../ccoverexample/README.md) explores the opposite
  arrangement.

[Next, feed C coverage to Go](../ccoverexample/README.md)
