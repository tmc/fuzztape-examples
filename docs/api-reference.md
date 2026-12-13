---
title: "API & Capability Tour"
description: Map of fuzztape v0.6.0 capabilities across fuzztape-examples, CLI commands, go test flags, and pkg.go.dev package links.
---

How `fuzztape v0.6.0` packages, APIs, flags, and CLI tools map across `fuzztape-examples`.

## Capability tour

| Capability | Release | Example & File | What It Demonstrates |
| --- | --- | --- | --- |
| `Machine`, `Op`, `When`, `OpOver` | `v0.4.0` | [walstore/machine_test.go](https://github.com/tmc/fuzztape-examples/blob/main/walstore/machine_test.go), [leasepool/machine_test.go](https://github.com/tmc/fuzztape-examples/blob/main/leasepool/machine_test.go) | Stateful harnesses with guarded, weighted, and rejection-free collection operations |
| `Gen` (`SliceOf`, `OneOf`, `Weighted`, `IntRange`, `Float64Range`, `Rune`, `Duration`, `Pick`, `StringASCII`) | `v0.4.0`–`v0.5.0` | [framedstream/machine_test.go](https://github.com/tmc/fuzztape-examples/blob/main/framedstream/machine_test.go), [ttlcache/machine_test.go](https://github.com/tmc/fuzztape-examples/blob/main/ttlcache/machine_test.go), [c-libfuzzer/harness.go](https://github.com/tmc/fuzztape-examples/blob/main/c-libfuzzer/harness.go) | Structured packet, numeric, Unicode, timing, and key-value generators |
| `model.Pair` (`*fuzztape.T` callbacks) | `v0.4.0` | [transferledger/machine_test.go](https://github.com/tmc/fuzztape-examples/blob/main/transferledger/machine_test.go), [ccoverexample/machine_test.go](https://github.com/tmc/fuzztape-examples/blob/main/ccoverexample/machine_test.go) | Differential testing against a specification or reference model |
| `T.Rejectf` | `v0.4.0` | [transferledger/machine_test.go](https://github.com/tmc/fuzztape-examples/blob/main/transferledger/machine_test.go) | Precondition rejection with rejection-rate observation (`When` vs. `OpOver` vs. `T.Rejectf`) |
| `repro` (`Source`, `WriteFile`, `Test`) | `v0.4.0` | [walstore/corpus_test.go](https://github.com/tmc/fuzztape-examples/blob/main/walstore/corpus_test.go), [ccoverexample/regression_test.go](https://github.com/tmc/fuzztape-examples/blob/main/ccoverexample/regression_test.go) | Automatic generation of standalone Go regression tests from failing tapes |
| `corpus.Audit` / `corpus.Save` | `v0.4.0` | [walstore/corpus_test.go](https://github.com/tmc/fuzztape-examples/blob/main/walstore/corpus_test.go), [c-libfuzzer/harness_test.go](https://github.com/tmc/fuzztape-examples/blob/main/c-libfuzzer/harness_test.go) | Corpus seed auditing, dead-seed detection, and saving shrunk reproducers |
| `stats.Report.Check` | `v0.4.0` | [walstore/stats_test.go](https://github.com/tmc/fuzztape-examples/blob/main/walstore/stats_test.go), [ttlcache/machine_test.go](https://github.com/tmc/fuzztape-examples/blob/main/ttlcache/machine_test.go) | Asserting op-share and fault-rate floors so harnesses cannot silently starve |
| `budget.Alloc` / `budget.Ledger` (`Ledger.Check`) | `v0.4.0` | [walstore/faults_test.go](https://github.com/tmc/fuzztape-examples/blob/main/walstore/faults_test.go), [boundedrecord/machine_test.go](https://github.com/tmc/fuzztape-examples/blob/main/boundedrecord/machine_test.go), [leasepool/machine_test.go](https://github.com/tmc/fuzztape-examples/blob/main/leasepool/machine_test.go), [ccoverexample/budget_test.go](https://github.com/tmc/fuzztape-examples/blob/main/ccoverexample/budget_test.go) | Allocation ceilings and resource/C-handle leak detection |
| `faults` (`ReadWriter`, `FailReadAfterOp`, `Conn`, `FS`, `CrashFS`, `Syscalls`) | `v0.4.0`–`v0.6.0` | [walstore/shortwrite_test.go](https://github.com/tmc/fuzztape-examples/blob/main/walstore/shortwrite_test.go), [framedstream/machine_test.go](https://github.com/tmc/fuzztape-examples/blob/main/framedstream/machine_test.go) | Tape-driven I/O, `net.Conn`, `fs.FS`, deterministic crash-FS, and `internal/poll` syscall fault injection |
| `sched` + `Bubble` + `sched.Explore` (DPOR) | `v0.4.0`–`v0.5.0` | [workqueue/machine_test.go](https://github.com/tmc/fuzztape-examples/blob/main/workqueue/machine_test.go), [walreset/machine_test.go](https://github.com/tmc/fuzztape-examples/blob/main/walreset/machine_test.go), [cachedstore/machine_test.go](https://github.com/tmc/fuzztape-examples/blob/main/cachedstore/machine_test.go) | Deterministic concurrency scheduling, `YieldAt` DPOR exploration, stall timeouts, and goroutine-leak checks |
| `linear` (`linear.Assert`, `Op.Done`, `Op.Expect`) | `v0.4.0`–`v0.5.0` | [workqueue/machine_test.go](https://github.com/tmc/fuzztape-examples/blob/main/workqueue/machine_test.go), [cachedstore/machine_test.go](https://github.com/tmc/fuzztape-examples/blob/main/cachedstore/machine_test.go) | Linearizability verification over concurrent operation histories, including pending ops |
| `tlaplus` (`Spec`, `Trace.Assert`) & `history` | `v0.4.0`–`v0.6.0` | [walstore/spec_test.go](https://github.com/tmc/fuzztape-examples/blob/main/walstore/spec_test.go), [walstore/testdata/WAL.tla](https://github.com/tmc/fuzztape-examples/blob/main/walstore/testdata/WAL.tla) | TLA+ state-transition and invariant checking plus JSONL trace reading/writing |
| `splice.Cross` | `v0.4.0` | [walstore/splice_test.go](https://github.com/tmc/fuzztape-examples/blob/main/walstore/splice_test.go) | Crossing corpus tapes cleanly at operation boundaries |
| `Prop` | `v0.5.0` | `fuzztape.Prop(t, iters, f)` | Stateless single-input property testing with choice shrinking, replay, and corpus saving |
| `Machine.Health` | `v0.5.0` | [fullstackshop/browserscript_test.go](https://github.com/tmc/fuzztape-examples/blob/main/fullstackshop/browserscript_test.go) | Default health checks catching high rejection/overrun rates and unapplied ops |
| `T.Target`, `T.Feature`, `Machine.Propose`, `Input`/`Draw` | `v0.5.0`–`v0.6.0` | `fuzztape` core | Score maximization, custom coverage features, and structured draw-patching proposals |
| `Machine.OnFailure`, `OnExec`, `Shrink`, `ExecTest` | `v0.5.0`–`v0.6.0` | [ttlcache/replay_test.go](https://github.com/tmc/fuzztape-examples/blob/main/ttlcache/replay_test.go) | Failure/execution hooks, standalone shrinking without `*testing.T`, and bubbled `ExecTest` |
| `Tape.Span`, `Remaining`/`Advance`, `T.RecordArgs`, `Record.State` | `v0.5.0`–`v0.6.0` | `fuzztape` core | Shrinkable draw spans, raw bytes for foreign consumers, arg recording, and post-op state formatting |
| Verified `ft1_` replay tokens & `-fuzztape.report` | `v0.5.0`–`v0.6.0` | [ttlcache/replay_test.go](https://github.com/tmc/fuzztape-examples/blob/main/ttlcache/replay_test.go), [docs/replay.md](replay.md) | `EncodeReplayToken`/`DecodeReplayToken`, `-fuzztape.replay`, and JSONL verdicts |
| `regexgen` (`Matching`, `MustMatching`) | `v0.5.0` | `github.com/tmc/fuzztape/regexgen` | Drawing strings matching a Go regular expression, shrinking toward shortest match |
| `extcoverage` (`Table`, `Generate`) | `v0.6.0` | `github.com/tmc/fuzztape/extcoverage` | Feeding foreign C/C++/Rust/Swift 8-bit coverage counters to `go test -fuzz` |
| Cross-language `Machine.Exec` | `v0.4.0` | [c-libfuzzer/harness.go](https://github.com/tmc/fuzztape-examples/blob/main/c-libfuzzer/harness.go), [combined-libfuzzer/harness.go](https://github.com/tmc/fuzztape-examples/blob/main/combined-libfuzzer/harness.go), [swiftcoverexample/machine_test.go](https://github.com/tmc/fuzztape-examples/blob/main/swiftcoverexample/machine_test.go) | Engine-agnostic tape replay across Go, libFuzzer, C, and Swift |
| `cmd/fuzztape` (`list`, `run`, `matrix`, `test`, `overlay`, `covgen`) | `v0.4.0`–`v0.6.0` | [.github/workflows/ci.yml](https://github.com/tmc/fuzztape-examples/blob/main/.github/workflows/ci.yml) | Target discovery, budgeted fuzzing, CI matrices, guided `go test` with overlays, and `extcoverage` generation |

## `fuzztape` CLI commands

`go test -fuzz` selects one target in one package. The `fuzztape` command runs every target in a module with a separate budget for each (skipping nested modules; run it from inside the module you want to fuzz):

```sh
# List all discovered Fuzz* targets in the current module
go run github.com/tmc/fuzztape/cmd/fuzztape@v0.6.0 list

# Run every Fuzz* target in the current module with a 60s budget per target
go run github.com/tmc/fuzztape/cmd/fuzztape@v0.6.0 run -time 60s

# Emit a JSON matrix of relative package patterns for CI fan-out
go run github.com/tmc/fuzztape/cmd/fuzztape@v0.6.0 matrix

# Run go test with edge-coverage, comparison (REDQUEEN), and internal/poll syscall overlays (Go 1.26–1.27)
go run github.com/tmc/fuzztape/cmd/fuzztape@v0.6.0 test ./...

# Write the overlay files to a directory and print the -overlay JSON path
go run github.com/tmc/fuzztape/cmd/fuzztape@v0.6.0 overlay /tmp/ft-overlay

# Generate an extcoverage.Table for feeding foreign coverage counters to go test -fuzz
go run github.com/tmc/fuzztape/cmd/fuzztape@v0.6.0 covgen -n 4096 -digest-file libtarget.a targetCoverage

# Run against a nested module
(cd c-libfuzzer && go run github.com/tmc/fuzztape/cmd/fuzztape@v0.6.0 run -time 60s .)
```

### Common `go test` flags

All `-fuzztape.*` flags also have `FUZZTAPE_*` environment variable equivalents for `testing.Main` binaries (`FUZZTAPE_REPORT` also works across `go test ./...` packages that do not import `fuzztape`):

```sh
# Deterministic Machine.Run replay from a fixed seed (or -fuzztape.seed=name for test-name seed)
go test -v -run '^TestStore$' -fuzztape.seed=1 ./walstore/
go test -v -run '^TestStore$' -fuzztape.seed=name ./walstore/

# Replay a verified ft1_ token (honored by Run, Prop, and Fuzz)
go test -v -run '^TestReplayRefresh$' -fuzztape.replay=ft1_... ./ttlcache/

# Append JSONL verdicts (kind: failure, pass, rejected, health) for Run and Prop
go test -run '^TestStore$' -fuzztape.report=/tmp/verdict.jsonl ./walstore/

# Keep searching after the first failure and report each distinct failure kind
go test -run '^TestStore$' -fuzztape.failures=all ./walstore/

# Force byte-level shrinking only (escape hatch from default choice-level shrinking)
go test -run '^TestStore$' -fuzztape.shrink=bytes ./walstore/

# Run every case in a caseNNNN subtest (by default only failing cases use subtests)
go test -v -run '^TestStore$' -fuzztape.subtests ./walstore/

# Fuzz one specific target with Go's native engine
go test -run '^$' -fuzz '^FuzzStore$' -fuzztime 30s ./walstore/
```

## Package documentation (`pkg.go.dev`)

- [`github.com/tmc/fuzztape`](https://pkg.go.dev/github.com/tmc/fuzztape@v0.6.0) — Core `Machine`, `Prop`, `Tape`, `Op`, `Gen`, `OpOver`, `Health`, `Input`/`Draw`, `ft1_` replay tokens, and `-fuzztape.*` flags.
- [`github.com/tmc/fuzztape/model`](https://pkg.go.dev/github.com/tmc/fuzztape@v0.6.0/model) — `model.Pair`, `model.Init`, `model.Op`, `model.OpFunc`, `model.Do`, `model.Equal`, `model.EqualFunc`.
- [`github.com/tmc/fuzztape/repro`](https://pkg.go.dev/github.com/tmc/fuzztape@v0.6.0/repro) — `repro.Source`, `repro.File`, `repro.WriteFile`, `repro.Test`.
- [`github.com/tmc/fuzztape/corpus`](https://pkg.go.dev/github.com/tmc/fuzztape@v0.6.0/corpus) — `corpus.Audit`, `corpus.Save`, `corpus.ReadFile`.
- [`github.com/tmc/fuzztape/stats`](https://pkg.go.dev/github.com/tmc/fuzztape@v0.6.0/stats) — `stats.Wrap`, `stats.Report.Check`.
- [`github.com/tmc/fuzztape/budget`](https://pkg.go.dev/github.com/tmc/fuzztape@v0.6.0/budget) — `budget.Alloc`, `budget.Ledger`.
- [`github.com/tmc/fuzztape/faults`](https://pkg.go.dev/github.com/tmc/fuzztape@v0.6.0/faults) — `ReadWriter`, `FailReadAfterOp`, `Conn`, `FS`, `CrashFS`, and `Syscalls` (`internal/poll` overlay).
- [`github.com/tmc/fuzztape/sched`](https://pkg.go.dev/github.com/tmc/fuzztape@v0.6.0/sched) — Deterministic concurrency scheduler inside `testing/synctest` bubbles and `sched.Explore` (DPOR).
- [`github.com/tmc/fuzztape/linear`](https://pkg.go.dev/github.com/tmc/fuzztape@v0.6.0/linear) — `linear.Assert`, `linear.Check`, `linear.Op` (`Done`, `Expect`) history verification.
- [`github.com/tmc/fuzztape/tlaplus`](https://pkg.go.dev/github.com/tmc/fuzztape@v0.6.0/tlaplus) — TLA+ state-transition and `Trace.Assert` invariant checking.
- [`github.com/tmc/fuzztape/history`](https://pkg.go.dev/github.com/tmc/fuzztape@v0.6.0/history) — JSONL execution trace writer/reader (`Write`, `Read`) and in-Go TLA+ `Check`.
- [`github.com/tmc/fuzztape/splice`](https://pkg.go.dev/github.com/tmc/fuzztape@v0.6.0/splice) — Operation-boundary corpus tape crossing (`splice.Cross`).
- [`github.com/tmc/fuzztape/regexgen`](https://pkg.go.dev/github.com/tmc/fuzztape@v0.6.0/regexgen) — `Matching` and `MustMatching` regular-expression string generators.
- [`github.com/tmc/fuzztape/extcoverage`](https://pkg.go.dev/github.com/tmc/fuzztape@v0.6.0/extcoverage) — External 8-bit coverage counter tables (`Table`, `Layout`, `Generate`) for `go test -fuzz`.
