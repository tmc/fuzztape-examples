---
title: Feed C coverage to Go
description: Build a C target for deterministic tests, then study the pinned-overlay prototype for native go test fuzzing.
---

> [!WARNING]
> This directory is a research prototype. Its live-feedback path patches a
> version-pinned copy of Go's internal fuzzing package. On released Go and
> Fuzztape v0.5.0, use [Arrangement B](../c-libfuzzer/README.md) or
> [Arrangement C](../combined-libfuzzer/README.md) for live C coverage
> feedback. The generated `extcoverage` table (`exp/extcoverage` and
> `exp/cmd/covgen` in v0.5.0; planned top-level `extcoverage`/`covgen` in
> unreleased v0.6.0) is described in the
> [C and native guide](../docs/fuzzing-c-libraries.md).

The target is compiled outside the Go package. A bare `go test` cannot resolve
its symbols. Use the script, which builds a C archive under the system
temporary directory and supplies its path through `CGO_LDFLAGS`.

## Run the deterministic tests

From the examples root, with Clang and cgo available, run this command.

```sh
ccoverexample/scripts/test-local.sh
```

Verified on Go 1.26.3 and macOS arm64.

```text
ok  github.com/tmc/fuzztape-examples/ccoverexample
ok  github.com/tmc/fuzztape-examples/ccoverexample/internal/ccover
ok  github.com/tmc/fuzztape-examples/ccoverexample/internal/contract
```

The tests cover two independent questions.

| Test surface | Oracle | Planted defect |
| --- | --- | --- |
| C state machine | A Go model compares phase and depth after each recorded byte. | The phase-2 transition stalls. |
| Handle lifecycle | `budget.Ledger` balances acquire and release calls. | An error path leaks a C handle. |

The canaries first discover and shrink the defect in a fresh directory. They
then replay the tape on the repaired and faulty builds and check the failure
phase and operation. `TestReproMatchesRegressionFile` also checks that the
generated Go regression has not drifted.

## Understand the overlay experiment

The experimental path appends Clang `trace-pc-guard` counters to Go's native
counter vector. `scripts/make-overlay.sh` accepts only source hashes it knows.
A matching version string alone is insufficient.

Run `scripts/run-matrix.sh` only with a pinned Go binary that passes that hash
gate. The runner creates an evidence directory containing the binaries,
corpora, logs, hashes and `manifest.txt`. Its paired arms clear the Go fuzz
cache between runs and compare the same mutator seed with and without C
feedback. Wall-clock work-unit scheduling still makes repeated arms
nondeterministic, so treat the manifest as one measured run.

This documentation run did not execute the long-running matrix. The
deterministic script above passed. Historical methodology and controls remain
in [EVIDENCE.md](EVIDENCE.md).

## Read the design

- [External coverage design](design/EXTERNAL_C_COVERAGE.md)
- [dSYM attribution](design/DYLIB_DSYM_ATTRIBUTION.md)
- [Combined stock-toolchain example](../combined-libfuzzer/README.md)

[Next, inspect the Swift bridge](../swiftcoverexample/README.md)
