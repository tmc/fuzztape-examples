# fuzztape-examples

`fuzztape-examples` is the official worked-examples companion to [fuzztape](https://github.com/tmc/fuzztape): a progression of Go, C, and Swift systems with planted bugs, non-tautological oracles, and negative-control canaries that prove every oracle actually bites. `main` targets `github.com/tmc/fuzztape v0.4.0`, and the git history is the walkthrough (`introduce -> reproduce -> fix`):

	git log --reverse -p

`main` is green. The historical commits that add a seed are red on purpose: that is the commit where the bug is reproducible, and the next commit fixes it.

## Start here

If you are new to `fuzztape`, climb the three rungs in order:

1. **Rung 1 — Typed fuzzing (30s):** [framedstream](framedstream/README.md) ([framedstream/machine_test.go](framedstream/machine_test.go)) shows structured pure-Go generators (`Gen.SliceOf`, `Gen.OneOf`) and partial I/O fault injection (`faults.ReadWriter`, `ShortWrite`) checking exact byte conservation on retry.
2. **Rung 2 — First stateful `Machine` (2m):** [transferledger](transferledger/README.md) ([transferledger/machine_test.go](transferledger/machine_test.go)) drives both `Test` and `Fuzz` over one shared corpus with `model.Pair`, compares `When` vs. `OpOver` vs. `T.Rejectf`, and checks conservation of total supply rather than mirroring error branches.
3. **Rung 3 — Real system walkthrough (5m+):** [walstore](walstore/README.md) ([walstore/machine_test.go](walstore/machine_test.go)) combines a non-tautological crash-prefix oracle, a TLA+ specification (`WAL.tla`), I/O and allocation budgets, `repro` regression generation, and the git-history bug arc below.

## Capability tour

How `fuzztape v0.4.0` packages and APIs map across this repository:

| Capability | Release | Example & File | What It Demonstrates |
| --- | --- | --- | --- |
| `Machine`, `Op`, `When`, `OpOver` | `v0.4.0` | [walstore/machine_test.go](walstore/machine_test.go), [leasepool/machine_test.go](leasepool/machine_test.go) | Stateful harnesses with guarded, weighted, and rejection-free collection operations |
| `Gen` (`SliceOf`, `OneOf`, `Weighted`, `IntRange`, `Duration`, `Pick`, `StringASCII`) | `v0.4.0` | [framedstream/machine_test.go](framedstream/machine_test.go), [ttlcache/machine_test.go](ttlcache/machine_test.go), [c-libfuzzer/harness.go](c-libfuzzer/harness.go) | Structured packet, timing, and key-value generators |
| `model.Pair` (`*fuzztape.T` callbacks) | `v0.4.0` | [transferledger/machine_test.go](transferledger/machine_test.go), [ccoverexample/machine_test.go](ccoverexample/machine_test.go) | Differential testing against a specification or reference model |
| `T.Rejectf` | `v0.4.0` | [transferledger/machine_test.go](transferledger/machine_test.go) | Precondition rejection with rejection-rate observation (`When` vs. `OpOver` vs. `T.Rejectf`) |
| `repro` (`Source`, `WriteFile`, `Test`) | `v0.4.0` | [walstore/corpus_test.go](walstore/corpus_test.go), [ccoverexample/regression_test.go](ccoverexample/regression_test.go) | Automatic generation of standalone Go regression tests from failing tapes |
| `corpus.Audit` / `corpus.Save` | `v0.4.0` | [walstore/corpus_test.go](walstore/corpus_test.go), [c-libfuzzer/harness_test.go](c-libfuzzer/harness_test.go) | Corpus seed auditing, dead-seed detection, and saving shrunk reproducers |
| `stats.Report.Check` | `v0.4.0` | [walstore/stats_test.go](walstore/stats_test.go), [ttlcache/machine_test.go](ttlcache/machine_test.go) | Asserting op-share and fault-rate floors so harnesses cannot silently starve |
| `budget.Alloc` / `budget.Ledger` (`Ledger.Check`) | `v0.4.0` | [walstore/faults_test.go](walstore/faults_test.go), [boundedrecord/machine_test.go](boundedrecord/machine_test.go), [leasepool/machine_test.go](leasepool/machine_test.go), [ccoverexample/budget_test.go](ccoverexample/budget_test.go) | Allocation ceilings and resource/C-handle leak detection |
| `faults.ReadWriter` / `ShortWriteOp` | `v0.4.0` | [walstore/shortwrite_test.go](walstore/shortwrite_test.go), [framedstream/machine_test.go](framedstream/machine_test.go) | Tape-driven partial-write and transient I/O fault injection |
| `sched` + `Bubble` (`testing/synctest`) | `v0.4.0` | [workqueue/machine_test.go](workqueue/machine_test.go), [walreset/machine_test.go](walreset/machine_test.go), [cachedstore/machine_test.go](cachedstore/machine_test.go) | Deterministic concurrency scheduling, stall timeouts, and goroutine-leak checks |
| `linear` (`linear.Assert`, `Op.Done()`) | `v0.4.0` | [workqueue/machine_test.go](workqueue/machine_test.go), [cachedstore/machine_test.go](cachedstore/machine_test.go) | Linearizability verification over concurrent operation histories |
| `tlaplus` | `v0.4.0` | [walstore/spec_test.go](walstore/spec_test.go), [walstore/testdata/WAL.tla](walstore/testdata/WAL.tla) | Checking every observed state transition against a TLA+ specification |
| `splice.Cross` | `v0.4.0` | [walstore/splice_test.go](walstore/splice_test.go) | Crossing corpus tapes cleanly at operation boundaries |
| `-fuzztape.seed=N` | `v0.4.0` | [walstore/machine_test.go](walstore/machine_test.go) (all `Machine.Run` tests) | Deterministic pseudo-random `Machine.Run` replay from a fixed seed |
| Cross-language `Machine.Exec` | `v0.4.0` | [c-libfuzzer/harness.go](c-libfuzzer/harness.go), [combined-libfuzzer/harness.go](combined-libfuzzer/harness.go), [swiftcoverexample/machine_test.go](swiftcoverexample/machine_test.go) | Engine-agnostic tape replay across Go, libFuzzer, C, and Swift |

## Centerpiece walkthrough: `walstore`

The centerpiece system under test is `walstore`: a key-value store backed by a
write-ahead log, in the shape of Redis AOF or Bitcask. Mutations are
appended to a log kept in fixed-size segments; the live keys are held
in memory and rebuilt by replaying the log at `Open`.

### The machine

`walstore/machine_test.go` drives a `Store` and a reference map
through the same operations and compares them after every one — put,
get, delete, sync, reopen, crash.

Crash is the operation the reference exists for. A record written
after the last `Sync` may or may not survive a crash, so a recovered
store has no single correct state. It is checked instead against
every state some prefix of the unsynced mutations would leave:

	func (m *logModel) recover(t *fuzztape.T, got map[string]string)

That prefix property is the actual contract of a write-ahead log. A
weaker check — "the store equals the map" — rejects legal recoveries.
A vaguer one — "the store holds a subset of the map" — accepts a log
with a hole in it, which is the first bug below.

### Bug 1: acknowledged records lost after a recovery

A crash part way through a record leaves the log ending in the
remains of one. Replay stopped there, correctly. But the segment kept
its full length, so the next append landed *after* the remains, and
every later `Open` stopped at the same spot — a record written and
durably closed after a recovery was simply gone on the open after
that.

fuzztape found it on the fourth operation it tried. At the original
reproduction commit (`2bdd69f`), the saved seed replays with
fuzztape v0.3.0 as follows.

	--- FAIL: TestStore/seed/fuzztape-dfe855a09949204
	    reopen: walstore: replay seg-000000.log at offset 0: walstore: corrupt record
	    fuzztape: op sequence (4 ops):
	        put
	        crash
	        put
	        reopen

The final `reopen` is the failing operation.

By hand, in bytes: a 9-byte record cut to 6, then a `put` appending at
offset 6, then an open that cannot parse the 15 bytes that result.

What makes it a good example of the class:

- **It takes four operations.** No invariant on a single state catches
  it. The store is self-consistent at every point; it is the
  *sequence* — crash, recover, write, reopen — that is wrong.
- **The damage is silent and delayed.** The bad open is not the one
  after the crash. That one works.
- **Shrinking is what makes it readable.** The input that found it was
  95 random bytes; what it printed was four named operations.

Fixed in `walstore: cut the log back to the last readable record on
open`. After `storeMachine` evolved (`delete_live` moved to `OpOver`),
the current seed was regenerated as
`walstore/testdata/fuzz/FuzzStore/corpus-cd50428ab55ad029`, which
decodes to `put`, `crash`, `get`, `reopen`, `put`, `reopen`, `delete`.
`TestCorpusAudit` pins that sequence, and checks that the seed fails
at the second `reopen` with the truncation switched off and passes
with it on. [walstore/README.md](walstore/README.md) covers the
package in full.

**With `fuzztape v0.4.0`:** deterministic `Machine.Run` replay is
controllable via `-fuzztape.seed=N`, and `fuzztape/repro` (`Source`,
`WriteFile`, `Test`) turns any failing tape into a standalone Go
regression test:

	go test -v -run '^TestStore$' -fuzztape.seed=1 ./walstore/
	go test -v -run '^TestCanary$|^TestCorpusAudit$' ./walstore/

### Why negative controls matter

A committed seed alone is not a control: a broken or weakened oracle
still passes every saved seed. Every package in this repository runs
isolated subprocess canaries that plant a concrete bug, let
`Machine.Run` find and shrink a failing tape organically, and then
check the shrunk tape twice with `Machine.Exec` — it must fail on the
mutant and pass on the fixed implementation.

### What `walstore` exercises today

`walstore` covers the full lifecycle of a single-node WAL:

- **Tail truncation on open** (`TestCanary/store-skip-tail-truncate`):
  Bug 1 above — `Open` truncates torn tails so later appends stay
  readable.
- **Rollover durability** (`TestCanary/store-skip-roll-sync`): `crash` truncates
  every unsynced segment across the volume and can drop empty unsynced
  trailing segments, catching a missing `Sync` before segment rollover.
- **Short-write repair and transient I/O errors** (`FuzzFaultStore`,
  `TestCanary/fault-skip-short-repair`, `TestOpenTransientReadErrorDoesNotTruncate`):
  `faults.ShortWriteOp`, `faults.ReadWriter`, and mid-record read faults verify
  that partial writes are truncated back cleanly and transient read
  errors never truncate durable records.
- **Record-length overflow and allocation ceiling** (`budget.Alloc`,
  `TestRecordAllocBudget`, `TestCanary/alloc-skip-record-len-check`): `logReader`
  bounds `keyLen` and `valLen` against segment size and `maxRecordSize`
  without `uint64` overflow before allocating.
- **TLA+ oracle** ([walstore/spec_test.go](walstore/spec_test.go), [walstore/testdata/WAL.tla](walstore/testdata/WAL.tla)):
  `specMachine` drives the same operations and checks every observed state
  against the specification with `fuzztape/tlaplus`, instead of the
  hand-written prefix search. It runs in the default `go test`, with
  its own `TestCanary/spec-skip-*` controls.
- **Harness and corpus tooling**: rejection-free `delete_live` via
  `fuzztape.OpOver`, op-share and fault-rate floors via
  `stats.Report.Check`, operation-boundary crossing via `splice.Cross`,
  standalone regression generation via `repro.Source`/`repro.WriteFile`/`repro.Test`,
  and seed hygiene via `corpus.Audit`/`corpus.Save`, with each seed's op
  sequence and failure pinned by `Machine.Exec`.

## Running the repo

	go test -race ./...                              # root-module tests, canaries, and saved seeds
	go test -v -run '^TestStore$' -fuzztape.seed=1 ./walstore/
	go test -run '^$' -fuzz '^FuzzStore$' ./walstore/
	go test -run '^$' -fuzz '^FuzzStoreSpec$' ./walstore/
	go test -run '^$' -fuzz '^FuzzWALReset$' ./walreset/
	go test -run '^$' -fuzz '^FuzzCachedStore$' ./cachedstore/

`FuzzStore` and `TestStore` share one corpus, so a failure found either
way becomes a seed replayed by both. `FuzzWALReset` and
`FuzzCachedStore` exercise the fixed concurrency models; their
subprocess canaries keep the vulnerable interleavings live.

`go test -fuzz` selects one target in one package. The `fuzztape`
command runs every target in a module with a separate budget for each.
It skips nested modules. Run it from the module you want to fuzz.

	go run github.com/tmc/fuzztape/cmd/fuzztape@v0.4.0 list
	go run github.com/tmc/fuzztape/cmd/fuzztape@v0.4.0 run -time 60s
	(cd c-libfuzzer && go run github.com/tmc/fuzztape/cmd/fuzztape@v0.4.0 run -time 60s .)

CI runs `go vet ./...` and `go test -race -short ./...` across the root
and nested modules, discovers every fuzz target per module with
`fuzztape@v0.4.0`, and fans each target out into its own bounded job
([.github/workflows/ci.yml](.github/workflows/ci.yml)); the long arms
and `make fuzz` stay local.

## Concurrency & linearizability

Read the three concurrency examples in progression:

1. **[workqueue](workqueue/README.md)** — Minimal `sched` + `linear.Assert` stepping stone. Checks concurrent FIFO histories and catches both a sequential LIFO bug and a concurrency-only split-critical-section dequeue.
2. **[walreset](walreset/README.md)** — SQLite WAL-reset race under `testing/synctest`. Models the historical race described by [SQLite](https://www.sqlite.org/wal.html#the_wal_reset_bug) and [Tailscale](https://tailscale.com/blog/sqlite-wal-reset-bug) using `sched.Scheduler` inside a `Bubble`: the vulnerable model advances the WAL-index `backfill` mark without rechecking the WAL generation across a yield, while the fixed model rechecks it and passes every schedule. This models SQLite's test-only reproduction seam, not a claim that an ordinary timing test can force the upstream race.
3. **[cachedstore](cachedstore/README.md)** — Linearizable WAL-backed snapshot cache. Puts a lock-free `atomic.Pointer` snapshot cache in front of `walstore.Store`, checks concurrent `put`/`delete`/`get` histories with `sched` and `linear.Assert`, and reopens the underlying `MemVolume` at teardown to verify multi-segment WAL replay matches the last published snapshot. Its `racy: true` negative control snapshots the log, unlocks the mutex, yields, and publishes stale state — passing every single-threaded test while the canary shrinks a non-linearizable concurrent history.

## Focused Go pattern packages

Alongside `workqueue` above, these five pattern packages pair a reference
model or specification invariant with a fixed implementation, committed
seeds under `testdata/fuzz/`, `corpus.Audit`, `stats.Report.Check`, and
subprocess negative-control canaries:

| Example | Contract | Planted bug |
| --- | --- | --- |
| [framedstream](framedstream/README.md) | Partial I/O preserves exact bytes across retries (`faults.ReadWriter`, `Gen.SliceOf`/`OneOf`). | A short write drops the unwritten suffix. |
| [transferledger](transferledger/README.md) | Failed transfers preserve balances; successful transfers conserve total supply (`model.Pair`, `T.Rejectf`). | Debit before destination validation. |
| [leasepool](leasepool/README.md) | Failed initialization and closed leases release their resources (`budget.Ledger.Check`, `OpOver`). | An initialization error leaks an acquired resource. |
| [ttlcache](ttlcache/README.md) | Refreshed entries survive older expiration events (`Gen.Duration`, `Gen.Pick`). | An old expiration event deletes the replacement. |
| [boundedrecord](boundedrecord/README.md) | Reject oversized lengths before allocating payloads (`budget.Alloc`). | Allocation precedes length validation. |

Run them with `go test -race ./...`; each README gives a bounded fuzz
command and describes the model's limits.

## Fuzzing C & Swift libraries

Start with [docs/fuzzing-c-libraries.md](docs/fuzzing-c-libraries.md)
for the architecture diagrams and decision tree comparing how Go and
native coverage compose.

| Module | Tier | OS | Toolchain | ASan/UBSan | Bare `go test`? |
| --- | --- | --- | --- | --- | --- |
| [c-libfuzzer](c-libfuzzer/README.md) | Practical (Arrangement B) | Linux, macOS | Stock Go + LLVM clang | Yes (C side) | Yes (`go test -race ./...`) |
| [combined-libfuzzer](combined-libfuzzer/README.md) | Practical (Arrangement C) | Linux, macOS | Stock Go (`-d=libfuzzer`) + LLVM clang | No | Yes (`go test -race ./...`) |
| [ccoverexample](ccoverexample/README.md) | Research Prototype (Arrangement D) | Linux, macOS | Stock Go (tests/budget) or pinned Go overlay (live C feedback) | No | No (run `./scripts/test-local.sh`) |
| [swiftcoverexample](swiftcoverexample/README.md) | Research Prototype (Arrangement D) | macOS only | Xcode Swift + pinned Go overlay (live feedback) | No | No (run `./scripts/check-controls.sh`) |

### Stock-toolchain harnesses (use these today)

- **[c-libfuzzer](c-libfuzzer/README.md) (Arrangement B):** libFuzzer drives a Go `c-archive` (`Machine.Exec`) that decodes structured `Gen` packets into C parser operations, giving C edge coverage plus ASan/UBSan on stock Go and LLVM clang.
- **[combined-libfuzzer](combined-libfuzzer/README.md) (Arrangement C):** builds the Go side with `-d=libfuzzer` so one libFuzzer engine receives inline 8-bit counters from both Go and C. Its README is the from-scratch walkthrough; it finds the planted C authorization bug that defeats C-blind fuzzing, and replays libFuzzer crash artifacts directly in `go test` via `Machine.Exec`.

### Research / upstream prototypes (Arrangement D, pinned Go overlay)

> These two modules require a version-pinned Go source overlay (`internal/fuzz` external coverage provider) for live native edge feedback inside `go test -fuzz`, and are intended as upstream-proposal evidence rather than production templates. For combined feedback on a released toolchain today, use `combined-libfuzzer` above.

- **[ccoverexample](ccoverexample/README.md):** feeds Clang `trace-pc-guard` counters from an unmodified C state machine into `go test -fuzz` via the pinned overlay. On **stock Go** (via `./scripts/test-local.sh`), it also demonstrates `model.Pair`, `repro`, and [ccoverexample/budget_test.go](ccoverexample/budget_test.go) (`budget.Ledger.Check` catching a C handle leak across cgo).
- **[swiftcoverexample](swiftcoverexample/README.md):** macOS/Xcode-coupled extension of `ccoverexample` driving a Swift dylib with live edge feedback through the pinned Go overlay and offline `llvm-cov` source reports.
