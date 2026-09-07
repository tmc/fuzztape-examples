# Local evidence

Measured on macOS arm64 with Apple Swift 6.3.3
(`swiftlang-6.3.3.1.3 clang-2100.1.1.101`). Ordinary tests used Go 1.26.3;
overlay checks used the local Go command at
`~/tmp/ftusageexample-go-2ba7d609/bin/go`, accepted by the existing source hash gate.
The commands below regenerate the evidence; retained artifact paths are local
receipts, not portable dependencies.

| Check | Observed result |
| --- | --- |
| Instrumented Swift IR loaded by cgo | 20 registered guards in 256 buckets |
| Equal-length input prefixes | Every deeper phase introduced an unhit Swift edge |
| Reset and replay | Empty post-reset vector; identical replay counters |
| Fuzztape deep replay | Reached Swift phase 4 |
| Instrumentation disabled | `TestCoverage` failed with `guard count = 0` |
| Explicit source-profile flush from Go | Two nonempty profiles merged and exported successfully |
| Native source novelty | Four Swift regions reached only by deep replay |
| Source branch and MC/DC obligations | Swift emits neither population; `UNAVAILABLE-UPSTREAM` for this frontend |
| Identical source reports | Rejected for no new Swift source regions |
| Complete and zero overlay providers | Deterministic provider checks passed |
| Tagged provider without overlay | Link failure references `internal/fuzz.RegisterExternalCoverage` |
| Overlay fuzz smoke | 1,000 executions completed, eight new interesting inputs |

Receipts from the initial build:

- Edge tests: `~/tmp/ftusageexample/swiftcover.VXn5EZ/`
- Source profiles: `~/tmp/ftusageexample/swiftcover.JUzRwB/`
- Fuzz smoke: `~/tmp/ftusageexample/swiftcover.2Jq2XZ/`
- Full controls: `~/tmp/ftusageexample/swiftcover-controls.D65Fm1/`

Run the deterministic controls with:

```sh
SWIFTCOVER_GO=$HOME/tmp/ftusageexample-go-2ba7d609/bin/go \
  swiftcoverexample/scripts/check-controls.sh
```

The fuzz smoke establishes that the Swift provider runs with the pinned fuzz
driver. It does not establish a discovery-speed improvement or attribute all
interesting inputs to Swift; that requires paired, isolated-cache campaigns.
No ASan coexistence, Swift libFuzzer integration, asynchronous target execution,
crash-time profile recovery, cross-build region mapping, or corpus feeder has
been qualified here.

The deep source report at `~/tmp/ftusageexample/swiftcover.vHZQEd/deep.json`
contains 11 Swift regions (8 covered), but zero branch and MC/DC obligations.
Both empty summaries include `percent: 0`; that value is not a measured
coverage percentage. The parser explicitly reports `UNMEASURED` for absent or
empty branch/MC/DC summaries while keeping its region-novelty result separate.
A separate paired C/Swift control strengthens this observation. Re-exporting
BE0EC7C3's retained artifacts in `~/tmp/swift-mcdc-probe/` with Xcode's
`llvm-cov` reproduced these populations:

| Target | Covered / total regions | Covered / total branch outcomes | Covered / total MC/DC conditions |
| --- | --- | --- | --- |
| Swift (`p`, `m.profdata`) | 13 / 18 | 0 / 0 | 0 / 0 |
| C (`pc`, `mc.profdata`) | 15 / 18 | 7 / 12 | 1 / 4 |

The source files contain matching two-condition parser decisions; their argument
parsing and source layout differ, so whole-file region counts are not a parity
metric. The peer reports both builds used the Apple toolchain above; this check
independently verified the retained reports and source decisions, not their
original build commands. The nonempty C populations establish that these LLVM
reporting tools can read branch and MC/DC obligations. The Swift artifacts
contain none, despite populated code regions: this is an emission limitation
of that Swift build, not a zero-coverage result or a reporting-tool failure.

The generic parser retains `UNMEASURED` for absent/empty populations because an
empty report alone cannot diagnose compiler support. For these controlled Swift
artifacts, the stronger finding is **branch and MC/DC obligations not emitted**.
Swift's upstream frontend currently emits code and skipped regions, but no
branch regions; the C control in the table demonstrates that the same LLVM
reporting tools can consume those obligations when the frontend emits them.
The separate experimental compiler patch adds only bounded whole-decision
branch mappings, not MC/DC. Region novelty remains a valid, separate signal.
