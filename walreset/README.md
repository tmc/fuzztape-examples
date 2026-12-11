---
title: walreset — WAL-Reset Race
description: "Yield-instrumented model of the SQLite WAL-reset race checked with fuzztape/sched under testing/synctest."
---

`walreset` is a small model of the WAL-reset bug in SQLite. The model is
yield-instrumented and checked with fuzztape's `sched` package (fuzztape
v0.4.0). It is not SQLite code, and it does not drive SQLite.

## The bug being modeled

SQLite describes the bug in [section 11 of its WAL
documentation](https://sqlite.org/wal.html#the_wal_reset_bug). It was
found and fixed in March 2026. SQLite says it is likely present in
versions 3.7.0 through 3.51.2, and fixed in 3.51.3.
SQLite's account of the race has six steps:

1. A checkpoint completes, so the WAL may be reset.
2. A second checkpoint starts.
3. While the second checkpoint is starting, another connection commits
   a transaction. The commit resets the WAL and writes new frames at
   its start.
4. The second checkpoint does not notice the reset. It sets the
   WAL-index's backfill field as if part of the new WAL had already
   been copied to the database.
5. Further commits grow the WAL past the first checkpoint's size.
6. A third checkpoint skips the frames that step 4 marked as copied,
   and the database file is corrupt.

SQLite's developers could reproduce it only by adding a test hook
that times the commit in step 3. The page's 2026-08-24 update cites a
later reproducer that needs no hook.

## The model

`store` holds a four-page database (`db [4]int`) and the WAL's frames
(`wal []frame`, each frame one page and a value). It also holds a
`generation` counter that changes on every reset, and `backfill`, the WAL-index's count
of frames already copied to `db`. `newStore` starts in the state step 1
describes. The WAL holds one frame of generation 1, already copied.

- **`write(page)`** checks whether the WAL is fully backfilled and
  yields. If it still is, the write resets the WAL to a new generation.
  It then appends a frame with a fresh value.
- **`checkpoint`** snapshots the generation and frames and yields. It
  then copies the frames past `backfill` into `db` and sets `backfill`
  to the number of frames it saw.

The buggy model (`buggy: true`) is step 4. A checkpoint that resumes
after a reset still sets `backfill` from its stale frame count. The
fixed model drops a checkpoint whose generation changed while it was
parked. That fix belongs to the model; it is not a transcription of
SQLite's patch.

Many things are left out: separate connections, shared memory, locks,
readers and read marks, checksums, salts, multi-page transactions, and
the WAL file itself.

## Oracle

The harness keeps its own view of the database as committed before the
current generation (`baseDB`), plus the WAL it last saw. After every
op, and after every step of the teardown drain, `checkState` asserts
three things:

1. Generations never go backwards. A reset happens only once every
   frame of the old generation has been backfilled.
2. Within a generation, the WAL only grows by appending, and `backfill`
   never decreases and never passes `len(wal)`.
3. `db` equals `baseDB` with `wal[:backfill]` applied. Every frame the
   WAL-index claims was copied must actually be in `db`.

Invariant 3 detects step 4 itself, the moment the WAL-index claims a
frame that never reached `db`. Steps 5 and 6, where SQLite's corruption
first becomes visible, are not needed. After the drain, cleanup runs one
quiescent checkpoint. It then requires `backfill == len(wal)`, which
catches a checkpoint that does nothing.

## Ops

| op | weight | effect |
| --- | --- | --- |
| `checkpoint` | 1 | start a checkpoint on a scheduled goroutine |
| `write(page)` | 1 | start a write of page `0..3` on a scheduled goroutine |
| `step` | 4 | release one parked goroutine, chosen by the tape |

`write` is a `fuzztape.NewRecordedOp`, so failing sequences show the
page. Spawns are enabled while fewer than 4 goroutines are parked. A
sequence decodes at most 32 ops. The teardown drain releases goroutines
in spawn order: as of v0.3.0, `Step` indexes parked goroutines by spawn
order, and a spent tape always picks index 0.

## Retained seeds

Both seeds are exact schedules, built by hand. Spawn-order indexing
makes them replay the same way on every run. `TestWALResetSeeds` pins
each seed's op sequence, its schedule, and the final store of the fixed
model. For the buggy model, it pins the store at the moment of
violation, or requires a pass.

Bytes are decoded by v0.3.0's `Tape.IntN(n)`. Byte 0 means 0, byte 1
means 1, byte 2 means n-1, and byte 3 means the largest power of two
below n. With nothing parked, the op choice is out of 2: checkpoint 0,
write 1. With something parked, it is out of 6, and step is 2–5.

### `reset-race` (5 bytes, 3 ops)

| bytes | decision | SQLite step |
| --- | --- | --- |
| | `newStore`: generation 1 fully backfilled | 1 |
| `01 00` | write(0) | |
| `00` | checkpoint | |
| `03 01` | step: the checkpoint snapshots generation 1 (one frame) and yields | 2 |
| | tape ends; the drain runs the write: it sees a complete backfill, resets to generation 2, appends `{0 2}` | 3 |
| | the drain resumes the checkpoint | 4 |

The buggy model fails in the drain with the store at
`generation=2 wal=[{0 2}] backfill=1 db=[1 0 0 0]`. The WAL-index says
frame `{0 2}` was copied, but page 0 still holds 1. The fixed model
drops the stale checkpoint, and the final checkpoint copies the frame:
`backfill=1 db=[2 0 0 0]`.

### `same-generation-overlap` (22 bytes, 12 ops)

```text
write(0) step step checkpoint step write(0) step step checkpoint step step step
```

The first write resets to generation 2 and appends `{0 2}`. Checkpoint
C1 snapshots that one frame and parks. A second write appends `{0 3}`
to the same page. Checkpoint C2 snapshots both frames, then copies them
(`db[0]=3`, `backfill=2`). C1 resumes last, holding its one-frame view.
It must neither lower `backfill` to 1 nor write the older value back to
page 0. The planted bug is not on this path, and both models pass.

## Canary: organic discovery and shrinking

`TestWALResetCanary` runs the buggy model under `Machine.Run` in a
child process, with `-fuzztape.seed=1` and `cmd.Dir = t.TempDir()`. The
shrunk input Run saves there must be the only file the child writes.
The parent decodes it with `Machine.Exec` inside a `synctest` bubble.
It checks the exact op sequence, a `Check`-phase failure, and the store
as it was when the invariant broke. No log text is matched.

It shrinks to 9 ops (126 bytes):

```text
checkpoint write(0) checkpoint step write(1) step step step step

WAL-index claims 1 backfilled frames in generation 2, but DB pages [1 0 0 0]
!= expected [1 2 0 0] (wal=[{1 2}]) after schedule [checkpoint write write yield yield]
```

The schedule shows SQLite's steps 2 to 4:

- One checkpoint snapshots generation 1 and parks.
- Both writes see a fully backfilled WAL and park.
- The page-1 write resets the WAL to generation 2 and appends `{1 2}`.
- The checkpoint resumes and sets `backfill` to 1.

Page 1 of `db` is still 0. The second checkpoint and the page-0 write
play no part in the bug, and the shrinker could not remove them.

<Accordion title="Historical v0.3.0 notes">

Measured with `-fuzztape.seed=1`:

| | bytes | ops |
| --- | --- | --- |
| first failing case | 458 | 9 |
| shrunk by v0.3.0 | 126 | 9 |
| smallest known that fails in `Check` | 11 | 6 |
| `reset-race`, which fails in cleanup | 5 | 3 |

Over seeds 1 to 10, the shrunk sequences run from 6 to 15 ops (median
9.5).

Since v0.3.0, shrinking keeps the failure's identity, phase included.
The 6-op `Check` witness is `write(0) checkpoint step step step step`.
The organic failure occurs in `Check`, so shrinking can never reach the
3-op `reset-race`, which fails during the cleanup drain. Within `Check`,
two shrinker limits stop it short of 6 ops:

- deleting an earlier spawn shifts the index of every later `step`;
- the shrinker never replaces `IntN`'s 9-byte form with the equivalent
  1-byte one.

A budget-free shrinker with that replacement pass, written to measure
this, reached 14 bytes. It stayed at 9 ops, even when it could delete
runs of up to four ops.

Lowering `MaxOps` from 32 to 10 was measured and not adopted. Seed 1
did not change. Over seeds 1 to 10 the range narrowed to 6–10 ops
(median 9), but only because the cap truncates the random cases. It
would also cut `same-generation-overlap`, a 12-op seed, short, and limit
what the fixed model's random cases explore.

</Accordion>

## Run

From the module root (`fuzztape v0.4.0`):

```sh
go test -race -count=1 ./walreset
go test -count=5 ./walreset -run '^TestWALReset(Seeds|Canary)$' -v
go test ./walreset -run '^$' -fuzz '^FuzzWALReset$' -fuzztime=5s -parallel=1
```

On `fuzztape v0.4.0`, `TestWALResetCanary` uses `internal/canarytest`
(`Discover`, `HasShape`, and dual-`Exec` verifying the fixed model passes)
and `TestWALResetStats` uses `stats.Report.Check`:

```text
machine_test.go:319: shrunk to 126 bytes, 9 ops: ["checkpoint" "write(0)" "checkpoint" "step" "write(1)" "step" "step" "step" "step"]
```

`TestFixedWALResetPasses` replays the seeds and runs 300 random cases
against the fixed model. `TestWALResetStats` uses `stats.Report.Check` to fail
if any op never applied. `TestWALResetCorpusAudit` runs `corpus.Audit`
on `testdata/fuzz/FuzzWALReset`. The yield points model where SQLite's
threads can interleave. They do not substitute for `-race`, and the
model's correctness says nothing about SQLite's.
