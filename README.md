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

fuzztape found it on the fourth operation it tried:

	--- FAIL: TestStore/seed/fuzztape-dfe855a09949204
	    reopen: walstore: replay seg-000000.log at offset 0: corrupt record
	    fuzztape: op sequence (3 ops):
	        put
	        crash
	        put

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
open`. Seed: `walstore/testdata/fuzz/FuzzStore/`.

## Running it

	go test ./...                      # replays every saved seed, then 2000 random cases
	go test -run '^$' -fuzz FuzzStore ./walstore/
	go test -run '^$' -fuzz FuzzWALReset ./walreset/

`FuzzStore` and `TestStore` share one corpus, so a failure found either
way becomes a seed replayed by both. `FuzzWALReset` exercises the fixed
WAL-reset model; its test canary keeps the vulnerable interleaving live.

`-fuzz` takes one target in one package, so `go test -fuzz ./...` fuzzes
one arbitrary target and never reaches the rest. To give every target in
a module its own budget:

	go run github.com/tmc/fuzztape/cmd/fuzztape list .
	go run github.com/tmc/fuzztape/cmd/fuzztape run -time 60s .

It discovers targets by parsing the test files, so it does not stop at a
nested `go.mod`; run it once per module. CI does exactly that, fanning
the targets out one job apiece with a short budget
([.github/workflows/ci.yml](.github/workflows/ci.yml)); the long arms and
`make fuzz` stay local.

## Status

Bug 1 is done end to end. Still to come, each in the same
introduce/reproduce/fix shape:

- **Unbounded allocation from a trusted length prefix** (`budget.Alloc`).
  The record decoder allocates `keyLen+valLen+crcLen` bytes before it
  can check the checksum that would tell it whether those lengths are
  sound — the checksum trails the record it covers, so it cannot
  vouch for the lengths that precede it. A survey of every single-bit
  flip of a 1600-byte segment has it requesting up to 65 *petabytes*.
  Note the ordering hazard this creates: an unbounded-allocation bug
  has to be found with a bounded runner (`Machine.Run`, which stops at
  the first failure) *before* a 16-worker `go test -fuzz` is pointed
  at it, or the failures are OOM kills instead of test results.
- **Keys resurrected by compaction** (`model`). Compaction drops a
  tombstone for a key it considers dead while an older, uncompacted
  segment still holds the superseded value.
- **Segment handles leaked on a failed write** (`budget.Ledger`,
  `faults`). Correct-looking for the whole run; wedges once the pool
  is exhausted, thousands of operations after the leak.
- **A read racing background compaction** (`sched`, `linear`).

## The SQLite WAL-reset race

`walreset` is a second example, this time of the historical SQLite
WAL-reset race described by [SQLite](https://www.sqlite.org/wal.html#walresetbug)
and by [Tailscale](https://tailscale.com/blog/sqlite-wal-reset-bug).
It starts just after the first complete checkpoint, then uses
`sched.Scheduler` to choose the order between a second checkpoint and
a writer. The writer resets the reusable WAL while that checkpoint is
between reading the old WAL's frame count and publishing its backfill
mark.

The vulnerable model advances that mark in the new WAL generation even
though it copied no frame from that generation. The Fuzztape canary
shrinks the schedule that exposes the impossible state; the fixed model
checks the generation after yielding and passes the same schedules.

This is a model of SQLite's test-only reproduction seam, not a claim
that an ordinary timing test can force the upstream race. SQLite says
its developers needed a source modification and `sqlite3_test_control`
to arrange the write at the exact checkpoint point.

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
