# Swift coverage example

This sibling of `ccoverexample` gathers coverage from a Swift state machine
called through cgo. It demonstrates two separate paths on macOS:

- **Live edge feedback:** Swift LLVM IR → Clang sanitizer coverage → the existing
  C recorder → the existing pinned Go `internal/fuzz` overlay.
- **Offline source coverage:** Swift profile instrumentation → explicit flush
  from Go → `llvm-profdata` → `llvm-cov` JSON and annotated Swift source.

The C recorder and Go overlay are reused directly from `../ccoverexample`.
Keep both directories together. This nested module does not change the parent
module or require a Go overlay for ordinary deterministic tests.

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
`~/tmp/ftusageexample/`. It retains the dylib, source and binary hashes, tool
versions, and intermediate files. Profile mode also retains shallow/deep
`.profraw`, `.profdata`, `.json`, and annotated `.txt` reports. A bare `go test`
does not build the Swift library; use the script to supply its linker flags.

The fixture advances through four Swift-only branches for bytes
`81 a6 50 c3`; zero resets it. Fuzztape consumes one operation selector before
each byte, so the equivalent tape is `00 81 00 a6 00 50 00 c3`.
The fuzz harness does not inspect Swift state. A separate deterministic replay
asserts the result. There is no planted crash in this example.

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

Only the Swift IR receives instrumentation. The existing C recorder is compiled
separately without it and linked into the same dylib. Reset clears Swift state
first, then clears counters so the reset function contributes no feedback.
Snapshot calls only the recorder; it does not call the instrumented Swift state
observer. The fixed 256-byte vector uses the C example's never-zero counters.
The coverage test rejects zero guards and counts above the collision-free limit.

The target and recorder are process-global and synchronous. Do not run parallel
tests or Swift tasks against them in one process. Go fuzz workers have separate
processes. This does not qualify arbitrary Swift concurrency, framework loading,
or optimized production binaries.

To give native `go test -fuzz` the Swift counters, use a Go command whose
`internal/fuzz` sources pass the C example's exact hash gate:

```sh
SWIFTCOVER_GO=$HOME/tmp/ftusageexample-go-2ba7d609/bin/go \
SWIFTCOVER_OVERLAY=1 \
  swiftcoverexample/scripts/test-local.sh \
  -run='^$' -fuzz=FuzzMachine -fuzztime=1000x -parallel=1 .
```

The overlay appends and bucketizes the Swift counters after Go's counters.
Standard `testing.F` has no external-coverage registration API. A tagged build
without the overlay must fail to link. `SWIFTCOVER_ZERO=1` with the overlay
registers an equally sized all-zero provider for a feedback control. Set
`SWIFTCOVER_GO` when running `check-controls.sh` to check both providers and the
missing-overlay link failure. See the C example's hash-gated
[overlay setup](../ccoverexample/scripts/make-overlay.sh); Go's version string
alone does not establish compatibility.

## Offline source coverage design

Profile mode compiles Swift directly with
`-profile-generate -profile-coverage-mapping`. A small Go executable replays
one byte sequence and calls a C wrapper for `__llvm_profile_write_file`.
It does not rely on Go process exit invoking C exit handlers. The wrapper
returns an error in edge builds, which have no profile runtime.

Each input runs in a fresh process with its own `LLVM_PROFILE_FILE`. Both
profiles are exported against the exact same freshly built dylib. The checker
requires matching Swift region identities and at least one previously unhit
region in the deep run. Identical reports must fail this check. A missing,
empty, failed, or unparseable profile is a failed measurement, never zero
coverage. The script retains the dylib SHA-256 alongside the profiles; it does
not assert that raw profiles carry a matching Mach-O UUID.

The measured Swift reports contain source regions but zero branch and MC/DC
obligations. LLVM's JSON nevertheless supplies `percent: 0` for both empty
metrics. The checker labels empty populations `UNMEASURED`, not 0% coverage.
On the tested Apple toolchain this is a known Swift frontend boundary: Swift
emits code and skipped regions, but no branch regions, so source-level branch
coverage and MC/DC are unavailable upstream. The same-clang C control emits
both populations. The passing region-novelty check establishes neither source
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
