# ftusageexample

A worked example of [fuzztape](https://github.com/tmc/fuzztape) on a
system with real bugs in it.

The system under test is `walstore`: a key-value store backed by a
write-ahead log, in the shape of Redis AOF or Bitcask. Mutations are
appended to a log kept in fixed-size segments; the live keys are held
in memory and rebuilt by replaying the log at `Open`.

**The git history is the walkthrough.** Each bug was introduced by an
ordinary-looking commit, reproduced by a corpus file the fuzzer
shrank, and fixed by the commit after it. Read it with:

	git log --reverse -p

`main` is green. The commits that add a seed are red on purpose: that
is the commit where the bug is reproducible, and the next one fixes
it.

## The machine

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

## Bug 1: acknowledged records lost after a recovery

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

## Running it

	go test ./...                      # runs root-module tests and saved seeds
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

	go run github.com/tmc/fuzztape/cmd/fuzztape list
	go run github.com/tmc/fuzztape/cmd/fuzztape run -time 60s
	(cd c-libfuzzer && go run github.com/tmc/fuzztape/cmd/fuzztape run -time 60s .)

CI discovers every module separately and fans each target out into its
own job with a short budget ([.github/workflows/ci.yml](.github/workflows/ci.yml));
the long arms and `make fuzz` stay local.

## What `walstore` exercises today

`walstore` covers the full lifecycle of a single-node WAL. Isolated
subprocess negative controls (`TestCanary` in `canary_test.go`) prove
each oracle fires when its invariant is broken. Each child saves its
shrunk input in a temporary directory, and the parent checks it with
`Machine.Exec`: the input must fail with the bug planted and pass
without it.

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
- **TLA+ oracle** (`spec_test.go`, `testdata/WAL.tla`): `specMachine`
  drives the same operations and checks every observed state against
  the specification with `fuzztape/tlaplus`, instead of the
  hand-written prefix search. It runs in the default `go test`, with
  its own `TestCanary/spec-skip-*` controls.
- **Harness and corpus tooling**: rejection-free `delete_live` via
  `fuzztape.OpOver`, op-frequency and fault-rate assertions via
  `stats.Wrap`, operation-boundary crossing via `splice.Cross`,
  standalone regression generation via `trace.Repro`/`trace.File`, and
  seed hygiene via `corpus.Audit`, with each seed's op sequence and
  failure pinned by `Machine.Exec`.

Resource-leak tracking (`budget.Ledger`) and concurrent linearizability
(`sched` + `linear`) live in dedicated examples below (`leasepool/`,
`ccoverexample/budget_test.go`, `cachedstore/`, and `workqueue/`).

## Concurrency examples: `walreset` and `cachedstore`

### [walreset](walreset/README.md) — SQLite WAL-reset race

`walreset` models the historical SQLite WAL-reset race described by
[SQLite](https://www.sqlite.org/wal.html#the_wal_reset_bug) and by
[Tailscale](https://tailscale.com/blog/sqlite-wal-reset-bug). Using
`sched.Scheduler` inside a `testing/synctest` bubble, it interleaves
concurrent checkpoints and writers against a four-page database model
and per-generation WAL frame log.

The vulnerable model advances the WAL-index `backfill` mark without
checking whether the WAL generation changed across the yield. The
subprocess canary finds a schedule in which the WAL index claims frames
that never reached the database, and the `reset-race` seed pins
SQLite's four steps as an exact 3-op schedule. The fixed model rechecks
the generation and passes every schedule. This is a
model of SQLite's test-only reproduction seam, not a claim that an
ordinary timing test can force the upstream race.

### [cachedstore](cachedstore/README.md) — linearizable WAL-backed cache

`cachedstore` puts a lock-free `atomic.Pointer` snapshot cache in front
of `walstore.Store` and checks concurrent `put`, `delete`, and `get`
histories with `fuzztape/sched` and `fuzztape/linear` (`linear.Assert`),
plus a teardown check that reopens the underlying `MemVolume` to verify
multi-segment WAL replay matches the last published snapshot.

Its negative control (`racy: true`) snapshots the log, unlocks the
mutex, yields, and then publishes to the cache — passing every
single-threaded test while `TestCachedStoreCanary` organically discovers
and shrinks a non-linearizable concurrent history.

## More Go examples

These six pattern packages pair a reference model with a fixed
implementation, committed disk seeds under `testdata/fuzz/`,
`corpus.Audit`, `stats.Wrap`, and both deterministic replay and organic
`Machine.Run` subprocess canaries.

| Example | Contract | Planted bug |
| --- | --- | --- |
| [boundedrecord](boundedrecord/README.md) | Reject oversized lengths before allocating payloads (`budget.Alloc`). | Allocation precedes length validation. |
| [leasepool](leasepool/README.md) | Failed initialization and closed leases release their resources (`budget.Ledger`, `OpOver`). | An initialization error leaks an acquired resource. |
| [transferledger](transferledger/README.md) | Failed transfers preserve balances; successful transfers conserve the total (`model.Pair`). | Debit before destination validation. |
| [ttlcache](ttlcache/README.md) | Refreshed entries survive older expiration events (`Duration`, `Pick`). | An old event deletes the replacement. |
| [framedstream](framedstream/README.md) | Partial I/O preserves the exact bytes needed for retry (`faults.ReadWriter`). | A short write drops the unwritten suffix. |
| [workqueue](workqueue/README.md) | Concurrent completed calls admit a legal FIFO ordering (`sched`, `linear`). | LIFO dequeue, plus a concurrency-only split dequeue. |

Run them with `go test ./...`; each README gives a bounded fuzz command
and describes the model's limits.

## Fuzzing C libraries

Three sibling examples fuzz C code through fuzztape, one per answer
to "who sees which coverage." [docs/fuzzing-c-libraries.md](docs/fuzzing-c-libraries.md)
explains how they relate and how to choose.

- **`ccoverexample`** keeps native `go test -fuzz` and demonstrates,
  as a version-pinned experiment, feeding Clang `trace-pc-guard`
  counters from an unmodified C state machine into the engine's
  coverage vector. A planted C-only authorization bug is the control.
- **`c-libfuzzer`** inverts ownership: libFuzzer drives, a fuzztape
  tape in a Go c-archive decodes each input into parser operations,
  and coverage plus ASan/UBSan come from the C side only.
- **`combined-libfuzzer`** builds the Go side with the compiler's
  libFuzzer mode as well, so one engine is guided by counters from
  both languages. Its README is the from-scratch walkthrough. It
  finds the same planted bug that defeats a C-blind fuzzer, on a
  released toolchain.

Each is its own module with its own README; the last two need an LLVM
clang whose runtime includes libFuzzer.

## Native coverage examples

[Swift coverage](swiftcoverexample/README.md) extends the
[C coverage experiment](ccoverexample/README.md) with a Swift dylib, live edge
feedback through the pinned Go overlay, and offline LLVM source reports.
