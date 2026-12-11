---
title: "Compare & FAQ"
description: Architectural comparison of fuzztape against go test -fuzz, pgregory.net/rapid, and hegel-go, plus answers to common engineering questions.
---

This page compares `fuzztape` against `go test -fuzz`, `pgregory.net/rapid`, and `hegel-go` (`hegel.dev`) on architecture and tradeoffs. It intentionally avoids single-machine microbenchmarks so every claim stays verifiable from the design of each tool.

## Architectural comparison

| Dimension | `fuzztape` | `go test -fuzz` (raw) | `pgregory.net/rapid` | `hegel-go` (`hegel.dev`) |
| --- | --- | --- | --- | --- |
| **Primary model** | Stateful `Machine` over a flat byte tape | Coverage-guided byte/primitive fuzzing | Property-based testing & state machines | Cross-language Hypothesis-style structured choice engine |
| **Shared `go test` / `-fuzz` corpus** | Yes — one `testdata/fuzz/` corpus drives `Machine.Run` and `Machine.Fuzz` | Built-in for raw `Fuzz*` targets only | Optional via `MakeFuzz` adapter | Separate engine/protocol lifecycle |
| **Shrinking model** | Op-boundary + byte-tape shrinking (`Machine.Splits`) | Byte-level minimization only | Integrated bitstream shrinking | Structured choice-tree shrinking (Hypothesis heritage) |
| **Concurrency determinism** | Built-in `sched` + `testing/synctest` `Bubble` + `linear.Assert` | None built in | None built in | None built in |
| **Dependency footprint** | Zero third-party deps (Go stdlib only) | Built into Go toolchain | Pure Go, zero external deps | Requires Hegel backend/protocol runtime |
| **Cross-language / engine bridge** | `Machine.Exec([]byte)` works under `go test`, libFuzzer, C, and Swift | Go-only (`-d=libfuzzer` for C) | Go-only | Multi-language by design (Python, Rust, Go, etc.) |
| **Regression export & lock-in** | `repro.WriteFile` emits gofmt-formatted Go tests; minimal op traces transcribe to plain `testing.T` | Saved `testdata/fuzz/` seed files | `-rapid.seed` / `rapid.Check` replay | Replay via Hegel test runner |

## Where `hegel-go` and `rapid` lead

Be candid about the tradeoffs before picking a tool:

- **Where `hegel-go` (`hegel.dev`) leads:** `hegel-go` inherits Hypothesis's structured choice-sequence engine and sophisticated shrinking passes over rich typed generators. For deeply nested algebraic data types, complex generator combinators, or teams sharing one property-testing model across multiple languages, `hegel-go`'s choice-node shrinking and search heuristics are stronger than raw byte-tape decoding.
- **Where `pgregory.net/rapid` leads:** `rapid` is battle-tested across the Go ecosystem with zero external dependencies, a concise `rapid.Check(t, ...)` API, and strong integrated shrinking for pure property-based tests where you do not need coverage-guided corpus persistence, `testing/synctest` scheduling, or libFuzzer interoperability.
- **Where `fuzztape` fits:** `fuzztape` is built for stateful Go systems where you want coverage-guided `go test -fuzz` and fast deterministic `go test` sharing one corpus, built-in `testing/synctest` concurrency scheduling + linearizability checks, I/O fault and allocation budgets, and engine-agnostic `Machine.Exec([]byte)` replay (including C/libFuzzer).

## Top 5 FAQ

### 1. Why not just use `go test -fuzz` directly?

Raw `go test -fuzz` hands you `[]byte` (or scalar primitives) and minimizes failures at the byte level. Writing a stateful harness by hand means re-implementing operation dispatch, preconditions, model pairing, op-level shrinking, corpus auditing, and readable failure traces on every package. `fuzztape` keeps Go's native coverage-guided fuzzer and `testdata/fuzz/` format while giving you named operations, op-boundary shrinking, and deterministic `Machine.Run` replay.

### 2. Why not `pgregory.net/rapid` or `hegel-go`?

If you want pure property-based testing with rich shrinking over typed generators and do not need coverage-guided `go test -fuzz` corpora, `rapid` or `hegel-go` are great choices. Choose `fuzztape` when you specifically want:

- One `testdata/fuzz/` corpus shared between `go test` and `go test -fuzz`.
- Deterministic concurrency testing with `sched`, `testing/synctest` bubbles, and `linear.Assert`.
- Engine-agnostic `Machine.Exec([]byte)` harnesses that also run under libFuzzer against C or Swift code.

### 3. Doesn't byte-tape decoding break when I add an operation?

Yes — a byte tape is a positional encoding, so changing the `Ops` slice or generator draws can change what an old seed decodes to. That is why `fuzztape` provides `corpus.Audit` and why every example in this repo pairs saved seeds with `TestCorpusAudit` and subprocess negative-control canaries (`TestCanary`). If a refactor silently changes what a seed means, `TestCorpusAudit` fails loudly instead of letting a stale seed pass vacuously.

### 4. Are we locked into `fuzztape` if we ever want to drop the dependency?

No. `fuzztape` has zero third-party dependencies of its own, and when it finds a bug it prints the minimal named operation sequence (such as `put`, `crash`, `put`, `reopen`).

<Tip>
**Zero lock-in:** `repro.WriteFile` turns any failing tape into a gofmt-formatted Go regression test with the shrunk operation trace in comments, and because the minimal sequence is just plain calls on your own types (`Put`, `Crash`, `Put`, `Open`), a transcribed regression test outlives `fuzztape` completely:

```sh
go mod edit -droprequire github.com/tmc/fuzztape && go test -run TestRegression
```
</Tip>

### 5. Why does `fuzztape` require Go 1.26+?

`fuzztape`'s `Bubble: true` mode and deterministic concurrency scheduler (`sched`) build directly on Go's standard library `testing/synctest` package without external runtimes or build tags. Targeting Go 1.26+ keeps the entire library dependency-free while supporting deterministic virtual time and goroutine-leak detection out of the box.
