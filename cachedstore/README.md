---
title: cachedstore — Snapshot Cache
description: "Concurrent snapshot cache over walstore.Store checked for linearizability with fuzztape/sched and fuzztape/linear."
---

`cachedstore` is a concurrent front end over [`walstore.Store`](../walstore/README.md),
checked for linearizability with fuzztape's `sched` and `linear` packages
(fuzztape v0.4.0).

## Contract

`put(k, v)` and `delete(k)` take a mutex around the write-ahead log. Each
then publishes a fresh snapshot map of the live keys through an
`atomic.Pointer`. `get(k)` loads the published snapshot without locking
and returns `(value, ok)`, so a key set to `""` stays distinct from an
absent key. Under concurrency the contract is linearizability: every
history of completed calls must be explained by some sequential order
that respects real time.

The obvious way to get this wrong is to publish the snapshot after
unlocking. Two writers can then publish out of order, and the cache
ends up older than a write that has already returned. Every
single-threaded caller still sees its own writes.

## Model and oracle

The reference state is `[4]cell`, one cell per key `a`–`d`. It is an
array, not a map, because `linear.Check` memoizes on the state, which
must be comparable. `step` is the sequential specification. A put sets
its cell, `""` included. A delete clears its cell. A get is legal only
if it returns the cell's value and presence flag. In the histories
below, `Key:0` through `Key:3` are `a` through `d`.

Cleanup checks, in order:

1. `sched.New`'s cleanup releases every parked goroutine in spawn order.
2. `linear.Assert` checks the completed history.
3. The published cache must equal `walstore.Store.Snapshot()`.
4. The store must close without error. Reopening its `MemVolume` must
   then replay the published snapshot. The segment size is 64 bytes,
   so even short sequences replay several segments.

## Ops

| op | weight | effect |
| --- | --- | --- |
| `put(k, v)` | 2 | start a put on a scheduled goroutine; `v` is `""`, `"x"` or `"y"` |
| `delete(k)` | 1 | start a delete on a scheduled goroutine |
| `get(k)` | 2 | start a get on a scheduled goroutine |
| `step` | 7 | release one parked goroutine, chosen by the tape |
| `settle` | 1 | release goroutines until none is parked |

The three calls are `fuzztape.NewRecordedOp`s, so a failing sequence
shows their arguments. They are enabled while fewer than 6 goroutines
are parked, which keeps the linearizability search small even on
histories with no legal order. Writes yield before taking the mutex and
after releasing it. Gets yield before loading the snapshot. A sequence
decodes at most 20 ops.

## Planted bug

With `racy` set, `mutate` releases the mutex, yields, and only then
stores its snapshot in the cache. `TestCachedStoreSingleThreadedRacy`
shows that this path passes every single-threaded check, reopen
included. The canary turns off checks 3 and 4, so the failure has to
come from `linear` alone.

## Retained seed: `stale-publish` (17 bytes, 6 ops)

This seed is an exact schedule, built by hand. `Step` indexes parked
goroutines in spawn order as of v0.3.0, so it replays the same way
every time. `TestCachedStoreStalePublish` pins its op sequence, its
schedule, and both histories.

Bytes are decoded by v0.3.0's `Tape.IntN(n)`. Byte 0 means 0, byte 1
means 1, byte 2 means n-1, and byte 3 means the largest power of two
below n. With nothing parked, the op choice is out of 5: put 0–1,
delete 2, get 3–4. With something parked, it is out of 13: step is 5–11
and settle is 12.

| bytes | decision |
| --- | --- |
| `00 01 01` | put(b, "x") |
| `00 00 01` | put(a, "x") |
| `03 01` | step: put(a) starts, yields before the mutex |
| `03 01` | step: put(a) commits, snapshots `{a:x}`, unlocks, yields |
| `02 00 00 00 00` | settle, in spawn order: put(b) commits, publishes `{a:x b:x}`, and returns; put(a) publishes its older snapshot and returns |
| `02 01` | get(b); the tape ends and the cleanup runs it |

The fixed store publishes under the mutex, so get(b) returns `"x"`.
The racy store fails:

```text
[0, 3) put({Kind:1 Key:0 Value:x}) = {Value: OK:false}
[1, 2) put({Kind:1 Key:1 Value:x}) = {Value: OK:false}
[4, 5) get({Kind:0 Key:1 Value:}) = {Value: OK:false}
```

put(b) returned at time 2, and get(b) began at time 4. In any legal
order, then, the put comes first. Nothing deletes `b`, so the get must
return `("x", true)`. It found `b` absent because put(a) took its
snapshot before put(b) committed, and published it after put(b) did.

## Canary: organic discovery and shrinking

`TestCachedStoreCanary` runs the racy store under `Machine.Run` in a
child process, with `-fuzztape.seed=1` and `cmd.Dir = t.TempDir()`. The
shrunk input Run saves there must be the only file the child writes.
The parent decodes it with `Machine.Exec` inside a `synctest` bubble.
It checks the exact op sequence, a `Cleanup`-phase failure,
`linear.Check` reporting false, and the exact history. No log text is
matched.

It shrinks to 13 ops (245 bytes):

```text
put(a, "") step step delete(d) step step step put(c, "") step step step step get(c)

[0, 1) put({Kind:1 Key:0 Value:}) = {Value: OK:false}
[2, 5) delete({Kind:2 Key:3 Value:}) = {Value: OK:false}
[3, 4) put({Kind:1 Key:2 Value:}) = {Value: OK:false}
[6, 7) get({Kind:0 Key:2 Value:}) = {Value: OK:false}
```

This is the same bug in a different shape. delete(d) snapshotted the
store before put(c, "") committed, and published that snapshot after
put(c) returned. put(c) finished at time 4, and get(c) began at 6, so
the get must return `("", true)`. It returned `("", false)`. Only the
presence flag tells the two apart, which is why `result` carries one.
The leading `put(a, "")` plays no part in the bug, and the shrinker
could not remove it.

<Accordion title="Historical v0.3.0 notes">

Measured with `-fuzztape.seed=1`:

| | first failing case | shrunk |
| --- | --- | --- |
| v0.2.0 | 17 ops | 245 bytes, 13 ops |
| v0.3.0 | 319 bytes, 17 ops | 245 bytes, 13 ops |
| smallest known | | 17 bytes, 6 ops (`stale-publish`) |

v0.3.0's shrinking changes left seed 1's result unchanged. Over seeds
1 to 10, v0.3.0 shrinks the race to between 5 and 15 ops (median 10.5).

The limits are in fuzztape's shrinker, not in this harness:

- **Op count.** Each `step` indexes the parked goroutines. Deleting an
  earlier spawn shifts every later index, so the schedule changes and
  the failure disappears. A budget-free shrinker, written to measure
  this, removed one op from the 13, even when it could delete runs of up
  to four ops.
- **Bytes.** Random bytes almost always take `IntN`'s 9-byte form. With
  a pass that replaces those 9 bytes with the equivalent 1-byte
  selector, the same budget-free shrinker reached 34 bytes. fuzztape's
  shrinker has no such pass.

Lowering `MaxOps` from 20 to 10 was measured and not adopted. Over
seeds 1 to 10 the shrunk sequences ran from 6 to 10 ops (median 10).
Seven of the ten sat exactly at the cap, and seed 1 grew from 245 to
303 bytes. The cap bounds the result; it does not help the shrinker
remove anything, and it halves what the fixed store's random cases
explore.

</Accordion>

## Not tested

The yield points sit before the mutex and after it. They do not
substitute for `-race`, because `sched` synchronizes every step. The
model has four keys and three values. Errors from the WAL are reported
but never injected. Fault injection lives in `walstore`.

## Run

From the module root (`fuzztape v0.4.0`):

```sh
go test -race -count=1 ./cachedstore
go test -count=5 ./cachedstore -run '^TestCachedStore(StalePublish|Canary)$' -v
go test ./cachedstore -run '^$' -fuzz '^FuzzCachedStore$' -fuzztime=5s -parallel=1
```

On `fuzztape v0.4.0`, `linear.Op.Done(out)` no longer takes `*History`,
`TestCachedStoreStats` uses `stats.Report.Check`, and `TestCachedStoreCanary`
uses `internal/canarytest` (`Discover`, `HasShape`, and dual-`Exec` verifying
the fixed store passes):

```text
machine_test.go:424: shrunk to 245 bytes, 13 ops: ["put(a, \"\")" "step" "step" "delete(d)" "step" "step" "step" "put(c, \"\")" "step" "step" "step" "step" "get(c)"]
```

`TestCachedStore` replays the seed and runs 500 random cases.
`TestCachedStoreStats` uses `stats.Report.Check` to fail if any op never applied.
`TestCachedStoreCorpusAudit` runs `corpus.Audit` on
`testdata/fuzz/FuzzCachedStore`.
