---
title: Measure Swift coverage
description: Build a Swift state machine called from Go and separate live edge feedback from offline source coverage.
---

<Warning>
This is a macOS and Xcode research prototype. The live `go test -fuzz`
feedback path uses the C example's pinned Go overlay. Ordinary deterministic
tests need the build script because the Swift dylib is compiled separately.
</Warning>

The fixture advances through four Swift-only branches for bytes
`81 a6 50 c3`. Fuzztape consumes an operation selector before each byte, so
the corresponding tape is `00 81 00 a6 00 50 00 c3`.

## Run the deterministic tests

From the examples root on macOS with Xcode command-line tools installed, run:

```sh
swiftcoverexample/scripts/test-local.sh
```

Verified on Go 1.26.3 and macOS arm64.

```text
ok  github.com/tmc/fuzztape-examples/swiftcoverexample
ok  github.com/tmc/fuzztape-examples/swiftcoverexample/internal/swiftcover
```

The `TestMachine` test applies every byte to Swift and to a Go reference model.
`TestSwiftBugCanary` enables a phase-4 defect, discovers it in a child process,
and requires the shrunk sequence to end at `step(0xc3)` with an apply failure.
The repaired build must pass the same tape.

## Choose a coverage path

| Path | Build | What it establishes |
| --- | --- | --- |
| Live edges | Swift IR through Clang `trace-pc-guard` | The Swift branch counters can guide a pinned Go fuzzing engine. |
| Source regions | Swift profile instrumentation and `llvm-cov` | A deep replay reaches regions that a shallow replay does not. |

Profile mode keeps its `.profraw`, `.profdata`, JSON and annotated text in the
temporary artifact directory printed by the script.

```sh
SWIFTCOVER_MODE=profile swiftcoverexample/scripts/test-local.sh
```

Swift and Clang must come from the same Xcode toolchain. LLVM IR is a compiler
interface, not a portable artifact. The target and recorder are process-global
and synchronous. These tests make no claim about Swift tasks, frameworks or
optimized production binaries.

## Run the controls

```sh
swiftcoverexample/scripts/check-controls.sh
```

Without `SWIFTCOVER_GO`, the script reports a partial pass and skips the
pinned-overlay controls. With a compatible binary, it also checks real and
all-zero providers plus the expected missing-overlay link failure. This docs
run verified the deterministic script and left the full overlay campaign
unmeasured.

See [EVIDENCE.md](EVIDENCE.md) for the retained evidence contract and the
[C prototype](../ccoverexample/README.md) for the overlay design.
