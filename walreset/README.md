# WAL-reset race

`walreset` models SQLite's historical WAL-reset race using `fuzztape/sched`
inside a `testing/synctest` bubble.

The store models a four-page database (`db [4]int`), a per-generation WAL
frame log (`[]frame`), a monotonically increasing generation counter, and the
WAL-index `backfill` mark. A writer checks whether `backfill == len(wal)`,
yields, and if the WAL is still fully backfilled resets it to a new generation
before appending a new frame with a unique monotonic value. A checkpoint
snapshots the current generation and WAL frames, yields, and then copies
unbackfilled frames to `db` and advances `backfill`.

## What is tested

- **Database contents & monotonicity oracle**: Instead of a ghost counter, the
  test harness independently tracks the committed pre-generation database
  (`baseDB`), generation transitions, and WAL prefix. After every op and every
  teardown step it asserts:
  1. Generations never regress and a reset occurs only after every frame of the
     prior generation was backfilled.
  2. Within a generation, the WAL is append-only and `backfill` is monotonic
     (`prevBackfill <= backfill <= len(wal)`).
  3. `db` matches `baseDB` with `wal[:backfill]` applied — catching
     cross-generation backfill corruption, stale overlapping checkpoints, and
     missing frame copies.
- **Checkpoint progress**: After draining the schedule, cleanup runs a quiescent
  checkpoint and asserts `backfill == len(wal)`, catching no-op checkpoints.
- **Negative control (`TestWALResetCanary`)**: With `buggy: true`, `checkpoint`
  omits the `gen != s.generation` check. Running in an isolated child process
  (`m.Name = ""`, `cmd.Dir = t.TempDir()`), the scheduler organically discovers
  and shrinks the reset interleaving.
- **Harness health**: `TestWALResetStats` (`stats.Wrap`) verifies all ops apply
  cleanly; `TestWALResetCorpusAudit` (`corpus.Audit`) audits
  `testdata/fuzz/FuzzWALReset`.

## Run

From the module root:

```sh
go test -race -count=1 ./walreset
go test -count=5 ./walreset -run '^TestWALResetCanary$'
go test ./walreset -run '^$' -fuzz '^FuzzWALReset$' -fuzztime=5s -parallel=1
```

## Bounds

Each run decodes at most 32 ops inside a `testing/synctest` bubble with
`Stall: 15s`, caps concurrent goroutines at `Parked() < 4`, and weights `step`
at 4. This is a small protocol model, not an SQLite driver, and covers only
the explicit yield boundaries in `checkpoint` and `write`.
