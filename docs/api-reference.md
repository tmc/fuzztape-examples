---
title: "API & Capability Tour"
description: Complete 16-row map of fuzztape v0.4.0 capabilities across fuzztape-examples, CLI commands, and pkg.go.dev package links.
---

How `fuzztape v0.4.0` packages, APIs, and CLI tools map across `fuzztape-examples`.

## Capability tour

| Capability | Release | Example & File | What It Demonstrates |
| --- | --- | --- | --- |
| `Machine`, `Op`, `When`, `OpOver` | `v0.4.0` | [walstore/machine_test.go](https://github.com/tmc/fuzztape-examples/blob/main/walstore/machine_test.go), [leasepool/machine_test.go](https://github.com/tmc/fuzztape-examples/blob/main/leasepool/machine_test.go) | Stateful harnesses with guarded, weighted, and rejection-free collection operations |
| `Gen` (`SliceOf`, `OneOf`, `Weighted`, `IntRange`, `Duration`, `Pick`, `StringASCII`) | `v0.4.0` | [framedstream/machine_test.go](https://github.com/tmc/fuzztape-examples/blob/main/framedstream/machine_test.go), [ttlcache/machine_test.go](https://github.com/tmc/fuzztape-examples/blob/main/ttlcache/machine_test.go), [c-libfuzzer/harness.go](https://github.com/tmc/fuzztape-examples/blob/main/c-libfuzzer/harness.go) | Structured packet, timing, and key-value generators |
| `model.Pair` (`*fuzztape.T` callbacks) | `v0.4.0` | [transferledger/machine_test.go](https://github.com/tmc/fuzztape-examples/blob/main/transferledger/machine_test.go), [ccoverexample/machine_test.go](https://github.com/tmc/fuzztape-examples/blob/main/ccoverexample/machine_test.go) | Differential testing against a specification or reference model |
| `T.Rejectf` | `v0.4.0` | [transferledger/machine_test.go](https://github.com/tmc/fuzztape-examples/blob/main/transferledger/machine_test.go) | Precondition rejection with rejection-rate observation (`When` vs. `OpOver` vs. `T.Rejectf`) |
| `repro` (`Source`, `WriteFile`, `Test`) | `v0.4.0` | [walstore/corpus_test.go](https://github.com/tmc/fuzztape-examples/blob/main/walstore/corpus_test.go), [ccoverexample/regression_test.go](https://github.com/tmc/fuzztape-examples/blob/main/ccoverexample/regression_test.go) | Automatic generation of standalone Go regression tests from failing tapes |
| `corpus.Audit` / `corpus.Save` | `v0.4.0` | [walstore/corpus_test.go](https://github.com/tmc/fuzztape-examples/blob/main/walstore/corpus_test.go), [c-libfuzzer/harness_test.go](https://github.com/tmc/fuzztape-examples/blob/main/c-libfuzzer/harness_test.go) | Corpus seed auditing, dead-seed detection, and saving shrunk reproducers |
| `stats.Report.Check` | `v0.4.0` | [walstore/stats_test.go](https://github.com/tmc/fuzztape-examples/blob/main/walstore/stats_test.go), [ttlcache/machine_test.go](https://github.com/tmc/fuzztape-examples/blob/main/ttlcache/machine_test.go) | Asserting op-share and fault-rate floors so harnesses cannot silently starve |
| `budget.Alloc` / `budget.Ledger` (`Ledger.Check`) | `v0.4.0` | [walstore/faults_test.go](https://github.com/tmc/fuzztape-examples/blob/main/walstore/faults_test.go), [boundedrecord/machine_test.go](https://github.com/tmc/fuzztape-examples/blob/main/boundedrecord/machine_test.go), [leasepool/machine_test.go](https://github.com/tmc/fuzztape-examples/blob/main/leasepool/machine_test.go), [ccoverexample/budget_test.go](https://github.com/tmc/fuzztape-examples/blob/main/ccoverexample/budget_test.go) | Allocation ceilings and resource/C-handle leak detection |
| `faults.ReadWriter` / `ShortWriteOp` | `v0.4.0` | [walstore/shortwrite_test.go](https://github.com/tmc/fuzztape-examples/blob/main/walstore/shortwrite_test.go), [framedstream/machine_test.go](https://github.com/tmc/fuzztape-examples/blob/main/framedstream/machine_test.go) | Tape-driven partial-write and transient I/O fault injection |
| `sched` + `Bubble` (`testing/synctest`) | `v0.4.0` | [workqueue/machine_test.go](https://github.com/tmc/fuzztape-examples/blob/main/workqueue/machine_test.go), [walreset/machine_test.go](https://github.com/tmc/fuzztape-examples/blob/main/walreset/machine_test.go), [cachedstore/machine_test.go](https://github.com/tmc/fuzztape-examples/blob/main/cachedstore/machine_test.go) | Deterministic concurrency scheduling, stall timeouts, and goroutine-leak checks |
| `linear` (`linear.Assert`, `Op.Done()`) | `v0.4.0` | [workqueue/machine_test.go](https://github.com/tmc/fuzztape-examples/blob/main/workqueue/machine_test.go), [cachedstore/machine_test.go](https://github.com/tmc/fuzztape-examples/blob/main/cachedstore/machine_test.go) | Linearizability verification over concurrent operation histories |
| `tlaplus` | `v0.4.0` | [walstore/spec_test.go](https://github.com/tmc/fuzztape-examples/blob/main/walstore/spec_test.go), [walstore/testdata/WAL.tla](https://github.com/tmc/fuzztape-examples/blob/main/walstore/testdata/WAL.tla) | Checking every observed state transition against a TLA+ specification |
| `splice.Cross` | `v0.4.0` | [walstore/splice_test.go](https://github.com/tmc/fuzztape-examples/blob/main/walstore/splice_test.go) | Crossing corpus tapes cleanly at operation boundaries |
| `-fuzztape.seed=N` | `v0.4.0` | [walstore/machine_test.go](https://github.com/tmc/fuzztape-examples/blob/main/walstore/machine_test.go) (all `Machine.Run` tests) | Deterministic pseudo-random `Machine.Run` replay from a fixed seed |
| Cross-language `Machine.Exec` | `v0.4.0` | [c-libfuzzer/harness.go](https://github.com/tmc/fuzztape-examples/blob/main/c-libfuzzer/harness.go), [combined-libfuzzer/harness.go](https://github.com/tmc/fuzztape-examples/blob/main/combined-libfuzzer/harness.go), [swiftcoverexample/machine_test.go](https://github.com/tmc/fuzztape-examples/blob/main/swiftcoverexample/machine_test.go) | Engine-agnostic tape replay across Go, libFuzzer, C, and Swift |
| `cmd/fuzztape` (`list`, `run`) | `v0.4.0` | [.github/workflows/ci.yml](https://github.com/tmc/fuzztape-examples/blob/main/.github/workflows/ci.yml) | Module-wide fuzz target discovery and per-target budgeted execution |

## `fuzztape` CLI commands

`go test -fuzz` selects one target in one package. The `fuzztape` command runs every target in a module with a separate budget for each (skipping nested modules; run it from inside the module you want to fuzz):

```sh
# List all discovered Fuzz* targets in the current module
go run github.com/tmc/fuzztape/cmd/fuzztape@v0.4.0 list

# Run every Fuzz* target in the current module with a 60s budget per target
go run github.com/tmc/fuzztape/cmd/fuzztape@v0.4.0 run -time 60s

# Run against a nested module
(cd c-libfuzzer && go run github.com/tmc/fuzztape/cmd/fuzztape@v0.4.0 run -time 60s .)
```

### Common `go test` flags

```sh
# Deterministic Machine.Run replay from a fixed seed
go test -v -run '^TestStore$' -fuzztape.seed=1 ./walstore/

# Fuzz one specific target with Go's native engine
go test -run '^$' -fuzz '^FuzzStore$' -fuzztime 30s ./walstore/
```

## Package documentation (`pkg.go.dev`)

- [`github.com/tmc/fuzztape`](https://pkg.go.dev/github.com/tmc/fuzztape@v0.4.0) — Core `Machine`, `Tape`, `Op`, `Gen`, `OpOver`, and `-fuzztape.seed`.
- [`github.com/tmc/fuzztape/model`](https://pkg.go.dev/github.com/tmc/fuzztape@v0.4.0/model) — `model.Pair`, `model.Init`, `model.Op`, `model.Equal`, `model.EqualFunc`.
- [`github.com/tmc/fuzztape/repro`](https://pkg.go.dev/github.com/tmc/fuzztape@v0.4.0/repro) — `repro.Source`, `repro.File`, `repro.WriteFile`, `repro.Test`.
- [`github.com/tmc/fuzztape/corpus`](https://pkg.go.dev/github.com/tmc/fuzztape@v0.4.0/corpus) — `corpus.Audit`, `corpus.Save`, `corpus.ReadFile`.
- [`github.com/tmc/fuzztape/stats`](https://pkg.go.dev/github.com/tmc/fuzztape@v0.4.0/stats) — `stats.Wrap`, `stats.Report.Check`.
- [`github.com/tmc/fuzztape/budget`](https://pkg.go.dev/github.com/tmc/fuzztape@v0.4.0/budget) — `budget.Alloc`, `budget.Ledger`.
- [`github.com/tmc/fuzztape/faults`](https://pkg.go.dev/github.com/tmc/fuzztape@v0.4.0/faults) — `faults.ReadWriter`, `faults.ShortWriteOp`, `faults.FailWriteOp`, `faults.FailReadOp`.
- [`github.com/tmc/fuzztape/sched`](https://pkg.go.dev/github.com/tmc/fuzztape@v0.4.0/sched) — Deterministic concurrency scheduler inside `testing/synctest` bubbles.
- [`github.com/tmc/fuzztape/linear`](https://pkg.go.dev/github.com/tmc/fuzztape@v0.4.0/linear) — `linear.Assert`, `linear.Op` history verification.
- [`github.com/tmc/fuzztape/tlaplus`](https://pkg.go.dev/github.com/tmc/fuzztape@v0.4.0/tlaplus) — TLA+ state-transition oracle checking.
- [`github.com/tmc/fuzztape/splice`](https://pkg.go.dev/github.com/tmc/fuzztape@v0.4.0/splice) — Operation-boundary corpus tape crossing (`splice.Cross`).
