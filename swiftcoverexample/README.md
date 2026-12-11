---
title: swiftcoverexample (Prototype)
description: macOS/Xcode research prototype collecting live sanitizer edge feedback and offline llvm-cov source regions from a Swift state machine called through cgo.
---

<Warning>
This module is a **macOS/Xcode research prototype**, not a supported fuzztape or Go API. Live Swift edge feedback into `go test -fuzz` requires a version-pinned Go `internal/fuzz` overlay (`SWIFTCOVER_GO`), and bare `go test` fails because `libswiftcover.dylib` is built externally — run `./scripts/test-local.sh` or `./scripts/check-controls.sh`.
</Warning>

| Tier | OS | Toolchain | ASan/UBSan | Bare `go test`? |
| --- | --- | --- | --- | --- |
| Research / Upstream Prototype (Arrangement D) | macOS (Darwin) | Xcode Swift/Clang/LLVM, cgo, Python 3, Go 1.26.3+ (hash-pinned Go overlay for live fuzzing) | Not qualified | No — use `./scripts/test-local.sh` to build `libswiftcover.dylib` and set `CGO_LDFLAGS` |

This sibling of `ccoverexample` is a macOS/Xcode-coupled research prototype that
gathers coverage from a Swift state machine called through cgo. See
[Testing C libraries from Go with fuzztape](../docs/fuzzing-c-libraries.md)
for the broader design context and how this relates to the practical stock-toolchain
C arrangements.

It demonstrates two separate paths on macOS:

- **Live edge feedback:** Swift LLVM IR → Clang sanitizer coverage → the shared
  C recorder → the existing pinned Go `internal/fuzz` overlay.
- **Offline source coverage:** Swift profile instrumentation → explicit flush
  from Go → `llvm-profdata` → `llvm-cov` JSON and annotated Swift source.

The C recorder implementation (`recorder.c`) and Go overlay are reused from
`../ccoverexample`; the Go bridge declares only the `fuzztape_cov_*` recorder
interface in its own local header (`internal/swiftcover/recorder.h`). Keep both
directories together. This nested module does not change the parent module or
require a Go overlay for ordinary deterministic tests.

## Run

Requires macOS, Xcode's Swift/Clang/LLVM tools, cgo, Python 3 for the
source-report check, and Go 1.26.3 or later for ordinary runs. The overlay
experiment also needs the exact Go toolchain accepted by the C example's
source hash gate; `SWIFTCOVER_GO` selects it. The first Go build downloads
Fuzztape.
From the repository root:

```sh
swiftcoverexample/scripts/test-local.sh
SWIFTCOVER_MODE=profile swiftcoverexample/scripts/test-local.sh
swiftcoverexample/scripts/check-controls.sh
```

Each invocation prints its unique artifact directory under
`${TMPDIR:-/tmp}` (`swiftcover.XXXXXX` or `swiftcover-controls.XXXXXX`). It
retains the dylib, source and binary hashes, tool
versions, and intermediate files. Profile mode also retains shallow/deep
`.profraw`, `.profdata`, `.json`, and annotated `.txt` reports. A bare `go test`
does not build the Swift library; use the script to supply its linker flags.

The fixture advances through four Swift-only branches for bytes
`81 a6 50 c3`; zero resets it. Fuzztape consumes one operation selector before
each byte, so the equivalent tape is `00 81 00 a6 00 50 00 c3`.

`FuzzMachine` drives Swift without inspecting `Phase()`, so branch feedback in
fuzz mode must come from Swift sanitizer counters. Separately, `TestMachine`
runs a `fuzztape/model.Pair` differential test (2,000 `Machine.Run` cases)
comparing the phase Swift reports after each step with a Go reference model.
Its steps are built with `fuzztape.NewRecordedOp`, so `Machine.Exec` reports
the byte each step fed to Swift.

`TestSwiftBugCanary` enables the gated phase-4 Swift bug with
`swiftcover.SetBug(true)` and runs that differential test from random inputs
in a child process whose working directory is a `t.TempDir`, so the shrunk
input `Run` saves lands there. The child replays it with `Exec` and returns
the result as JSON. The test requires that the shrunk sequence ends in the
`step(0xc3)` where Swift resets to phase 0 and the model reaches phase 4,
and that the failure is in `PhaseApply` at that op. Shrinking keeps the
original failure but does not always reach the shortest sequence, so the test
does not require it.

<Accordion title="Historical v0.3.0 notes">

In `fuzztape v0.3.0`, `PhaseApply` was named `Apply`. Over 200 unseeded runs
with `fuzztape v0.3.0`, 197 shrank to exactly
`step(0x81) step(0xa6) step(0x50) step(0xc3)` and 3 kept a leading
`step(0x0)`.

</Accordion>

### Verified output (`fuzztape v0.4.0`)

From `swiftcoverexample/`:

```sh
GOWORK=off go vet ./...
./scripts/check-controls.sh
```

Observed output (macOS arm64, `SWIFTCOVER_GO` unset):

```text
control logs: /var/folders/.../T/swiftcover-controls.XXXXXX
PASS (partial; overlay controls skipped because SWIFTCOVER_GO is unset): positive runs and expected control failures; logs in /var/folders/.../T/swiftcover-controls.XXXXXX
```

Key lines from `edges.log` and `profile.log`:

```text
=== RUN   TestSwiftBugCanary
    machine_test.go:161: shrunk records: ["step(0x81)" "step(0xa6)" "step(0x50)" "step(0xc3)"]
--- PASS: TestSwiftBugCanary (0.02s)
ok  	github.com/tmc/fuzztape-examples/swiftcoverexample	0.417s
=== RUN   TestCoverage
    bridge_test.go:23: Swift guards: 24
--- PASS: TestCoverage (0.00s)
ok  	github.com/tmc/fuzztape-examples/swiftcoverexample/internal/swiftcover	0.368s
shallow: phase=0
deep: phase=4
UNMEASURED: shallow Swift branches: no coverage obligations reported
UNMEASURED: shallow Swift mcdc: no coverage obligations reported
UNMEASURED: deep Swift branches: no coverage obligations reported
UNMEASURED: deep Swift mcdc: no coverage obligations reported
PASS: 6 Swift code regions reached only by deep replay
```

## Live feedback design

Apple Swift 6.3.3 on arm64 rejects standalone `-sanitize-coverage` and does not
support `-sanitize=fuzzer`. Enabling AddressSanitizer is another possible route,
but introduces a separate runtime integration question. This example instead
uses two explicit compilation stages:

```sh
swiftc -parse-as-library -emit-ir -Onone target.swift -o target.ll
clang -c -O0 -fsanitize-coverage=trace-pc-guard target.ll -o target.o
```

Use Swift and Clang from the same Xcode toolchain: LLVM IR is a compiler
interface, not a portable distribution format. The local tests establish
whether the actual generated target registers guards and produces branch
coverage. See LLVM's [SanitizerCoverage documentation](https://clang.llvm.org/docs/SanitizerCoverage.html)
for the callback contract.

Only the Swift IR receives instrumentation. The shared C recorder is compiled
separately without it and linked into the same dylib. Reset clears Swift state
first, then clears counters so the reset function contributes no feedback.
Snapshot calls only the recorder; it does not call the instrumented Swift state
observer. The fixed 256-byte vector uses the C example's never-zero counters.
The coverage test rejects zero guards and counts above the collision-free limit,
tracks cumulative seen edges across phases, and verifies the `0x00` reset edge.

The target and recorder are process-global and synchronous. Do not run parallel
tests or Swift tasks against them in one process. Go fuzz workers have separate
processes. This does not qualify arbitrary Swift concurrency, framework loading,
or optimized production binaries.

To give native `go test -fuzz` the Swift counters, use a Go command whose
`internal/fuzz` sources pass the C example's exact hash gate:

```sh
SWIFTCOVER_GO=/path/to/pinned-go/bin/go \
SWIFTCOVER_OVERLAY=1 \
  swiftcoverexample/scripts/test-local.sh \
  -run='^$' -fuzz=FuzzMachine -fuzztime=1000x -parallel=1 .
```

The overlay appends and bucketizes the Swift counters after Go's counters.
Standard `testing.F` has no external-coverage registration API. A tagged build
without the overlay must fail to link. `SWIFTCOVER_ZERO=1` with the overlay
registers an equally sized all-zero provider for a feedback control
(`SWIFTCOVER_ZERO=0` keeps real Swift coverage enabled). Set `SWIFTCOVER_GO`
when running `check-controls.sh` to run the full control suite (including both
providers and the missing-overlay link failure); when `SWIFTCOVER_GO` is unset,
`check-controls.sh` reports a partial pass. See the C example's hash-gated
[overlay setup](https://github.com/tmc/fuzztape-examples/blob/main/ccoverexample/scripts/make-overlay.sh); Go's version string
alone does not establish compatibility.

## Offline source coverage design

Profile mode compiles Swift directly with
`-profile-generate -profile-coverage-mapping`. A small Go executable replays
one byte sequence, flushes coverage through a C wrapper for
`__llvm_profile_write_file`, and reports the resulting `phase` so the runner
can verify shallow (`phase=0`) vs deep (`phase=4`) execution. It does not rely
on Go process exit invoking C exit handlers. The wrapper returns an error in
edge builds, which have no profile runtime.

Each input runs in a fresh process with its own `LLVM_PROFILE_FILE`. Both
profiles are exported against the exact same freshly built dylib. The checker
matches `target.swift` code regions (`kind == 0`), requires matching Swift
region identities, and requires at least four previously unhit code regions in
the deep run. Identical reports, mismatched region identities, and missing
Swift regions must all fail this check. A missing, empty, failed, or
unparseable profile is a failed measurement, never zero coverage. The script
retains the dylib SHA-256 alongside the profiles; it does not assert that raw
profiles carry a matching Mach-O UUID.

The measured Swift reports contain source regions but zero branch and MC/DC
obligations. LLVM's JSON nevertheless supplies `percent: 0` for both empty
metrics. The checker labels empty populations `UNMEASURED`, not 0% coverage.
On the tested Apple toolchain this is a known Swift frontend boundary: Swift
emits code and skipped regions, but no branch regions, so source-level branch
coverage and MC/DC are unavailable upstream. A same-clang C control emits both
populations. The passing region-novelty check establishes neither source
branch coverage nor MC/DC; sanitizer edge feedback is a separate measurement.
A consumer requiring branch coverage or MC/DC must reject these reports as
insufficient evidence.

The upstream discussion is tracked in
[swiftlang/swift#81730](https://github.com/swiftlang/swift/issues/81730).

This demonstrates collecting and comparing native source coverage. It does not
implement a corpus feeder. A future feeder should stage retained inputs and
explicitly restart ordinary Go fuzzing; a running fuzzer should not be assumed
to discover new corpus files. Source region identities apply to this one build
and must not be reused across rebuilt dylibs without validation.

Combined libFuzzer is another possible consumer of native instrumentation; this
example does not qualify it for Swift. The existing
[combined C/Go example](../combined-libfuzzer/README.md) is a separate experiment.

See [EVIDENCE.md](EVIDENCE.md) for the measured checks and their limits.
