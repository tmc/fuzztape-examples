---
title: workqueue — FIFO Queue
description: "Three-item concurrent FIFO queue checked for linearizability with fuzztape/sched and fuzztape/linear."
---

`workqueue` checks a three-item concurrent FIFO for linearizability with
fuzztape's `sched` and `linear` packages (originally written on fuzztape
v0.3.0, upgraded to v0.4.0). It is the minimal concurrency stepping stone
in this repository: read `workqueue` first, then [`walreset`](../walreset/README.md)
(SQLite WAL-reset race under `testing/synctest`), then
[`cachedstore`](../cachedstore/README.md) (WAL-backed concurrent snapshot cache).

## Contract

The queue is a mutex-protected ring of three integers. `enqueue(v)`
appends `v` and returns true, or returns false when the queue is full.
`dequeue()` removes and returns the oldest item, or returns `(0, false)`
when the queue is empty. Zero and duplicate values are ordinary items.
The types are private because the package exists to be tested.

Under concurrency the contract is linearizability: every completed
history must be explained by some sequential order of its calls that
respects real time. A call that returned before another began must come
first in that order.

## Model and oracle

`reference` holds the items in logical FIFO order in a three-element
array plus a length. It shifts on dequeue and never looks at the ring's
head index, so it shares no bookkeeping with the implementation. `step`
is the sequential specification: it checks both the value and the
success flag of each result. `linear.Assert` searches for a legal order
once the sequence has settled.

After every op, `Check` also asserts the ring's structural invariants:
`0 <= n <= capacity`, `0 <= head < capacity`, and every unused slot is 0.

## Ops

| op | weight | effect |
| --- | --- | --- |
| `enqueue(v)` | 1 | start an enqueue of `v` in `0..7` on a scheduled goroutine |
| `dequeue` | 1 | start a dequeue on a scheduled goroutine |
| `step` | 4 | release one parked goroutine, chosen by the tape |
| `settle` | 1 | release goroutines until none is parked |

`enqueue` is a `fuzztape.NewRecordedOp`, so a failing sequence shows the
value it drew. A goroutine started with `sched.Go` begins parked. When
the scheduler first releases it, it records the call's start in the
history and runs the queue method. Every call yields before taking
`mu` and again after releasing it, before returning; the split mutant
also yields between its two critical sections. So a call can overlap
others both before and after it takes effect.

When the sequence ends, `sched.New`'s cleanup releases the remaining
goroutines in spawn order (`Step` indexes parked goroutines by spawn
order as of v0.3.0). The cleanup then requires every started call to
have completed before it checks the history. At most 12 calls start per
sequence, and at most 64 ops are decoded.

## Planted bugs

Both mutants hold `mu` for every access, so neither is a data race:

1. **`mutantLIFO`** removes the newest item instead of the oldest. It
   breaks the contract even single-threaded.
2. **`mutantSplitDequeue`** reads the head under `mu`, unlocks, yields,
   and removes the head in a second critical section. Single-threaded it
   behaves exactly like the fixed queue: `TestQueueSplitDequeueSequential`
   runs every sequential case against it. Under interleaving, two
   dequeues can read the same head.

## Retained seeds

Both seeds are exact schedules: built by hand, byte by byte. Because
`Step` indexes parked goroutines in spawn order, they mean the same thing
on every run. `TestWorkqueueSeeds` pins each one's op sequence,
schedule, and history against the fixed queue. It also checks the
history that makes the seed's mutant fail.

The tables below use v0.3.0's `Tape.IntN(n)` decoding. Byte 0 means 0,
byte 1 means 1, byte 2 means n-1, and byte 3 means the largest power of
two below n. Any other byte reads 8 more bytes. The op choice is drawn
over the weights in op order. With a goroutine parked the total is 7:
0 is enqueue, 1 is dequeue, 2 through 5 are step, and 6 is settle. With
none parked, only enqueue (0) and dequeue (1) are enabled.

### `fifo-order` (29 bytes, 10 ops)

| bytes | decision |
| --- | --- |
| `00 01` | enqueue(1) |
| `02 00 00 00` | settle: run enqueue(1) to completion |
| `00 04 02 00 00 00 00 00 00 00` | enqueue(2); value 2 needs the 9-byte form |
| `03 00` | step: enqueue(2) starts, yields before `mu` |
| `01` | dequeue |
| `03 01` | step: dequeue starts, yields before `mu` |
| `03 00` | step: enqueue(2) appends 2, yields after `mu` |
| `03 01` | step: dequeue removes an item, yields after `mu` |
| `03 00` | step: enqueue(2) returns |
| `03 00` | step: dequeue returns |

Fixed queue:

```text
[0, 1) enqueue({Kind:0 Value:1}) = {Value:0 OK:true}
[2, 4) enqueue({Kind:0 Value:2}) = {Value:0 OK:true}
[3, 5) dequeue({Kind:1 Value:0}) = {Value:1 OK:true}
```

Here enqueue(2) and the dequeue overlap, so either may come first in a
legal order. But enqueue(1) returned before either began, so 1 is at the
head in every legal order, and the dequeue must return 1. `mutantLIFO`
returns 2 for the same schedule, and `linear` rejects that history.

### `duplicate-dequeue` (12 bytes, 6 ops)

| bytes | decision |
| --- | --- |
| `00 01` | enqueue(1) |
| `02 00 00 00` | settle: run enqueue(1) to completion |
| `01` | dequeue A (none parked: 1 is dequeue) |
| `01` | dequeue B |
| `03 01` | step: B starts, yields before `mu` |
| `03 01` | step: B takes the head (the mutant only reads it), yields |

The tape ends there. The cleanup releases A and then B in spawn order.
The fixed queue gives B the 1 and A an empty result. Under
`mutantSplitDequeue`, A runs while B is parked between reading the head
and removing it:

```text
[0, 1) enqueue({Kind:0 Value:1}) = {Value:0 OK:true}
[2, 5) dequeue({Kind:1 Value:0}) = {Value:1 OK:true}
[3, 4) dequeue({Kind:1 Value:0}) = {Value:1 OK:true}
```

Only one 1 was ever enqueued, and both dequeues returned it. No order
explains two successful removals of one item.

## Canaries: organic discovery and shrinking

`TestWorkqueueCanary` runs each mutant under `Machine.Run` in a child
process. The child uses `-fuzztape.seed=1` and runs in a `t.TempDir()`,
so the shrunk input that Run saves lands there. The parent requires that
this file is the only one the child wrote. It decodes the file with
`Machine.Exec` inside a `synctest` bubble and checks the structured
result: the exact op sequence (`Result.Records` with recorded
arguments), a `Cleanup`-phase failure, `linear.Check` reporting false,
and the exact history. No log text is matched.

`mutantLIFO` shrinks to 4 ops (38 bytes):

```text
enqueue(1) enqueue(0) dequeue enqueue(0)

[0, 1) enqueue({Kind:0 Value:1}) = {Value:0 OK:true}
[2, 3) enqueue({Kind:0 Value:0}) = {Value:0 OK:true}
[4, 5) dequeue({Kind:1 Value:0}) = {Value:0 OK:true}
[6, 7) enqueue({Kind:0 Value:0}) = {Value:0 OK:true}
```

The spawn-order drain ran the calls one after another. The queue held
1 then 0, and the dequeue returned the newer 0. The trailing enqueue is
left over: the shrinker did not remove it.

`mutantSplitDequeue` shrinks to 13 ops (236 bytes):

```text
enqueue(0) step settle enqueue(2) step step enqueue(5) step step
dequeue step dequeue settle

[0, 1) enqueue({Kind:0 Value:0}) = {Value:0 OK:true}
[2, 4) enqueue({Kind:0 Value:2}) = {Value:0 OK:true}
[3, 6) enqueue({Kind:0 Value:5}) = {Value:0 OK:true}
[5, 9) dequeue({Kind:1 Value:0}) = {Value:0 OK:true}
[7, 8) dequeue({Kind:1 Value:0}) = {Value:0 OK:true}
```

Only one 0 was enqueued, and it was at the head before either dequeue
began. Both dequeues returned it. In any legal order the second dequeue
must return 2 or 5.

<Accordion title="Historical v0.3.0 notes">

Measured with `-fuzztape.seed=1`, the same seed the canary pins:

| mutant | v0.3.0 first failing case | v0.2.0 shrunk | v0.3.0 shrunk | smallest known |
| --- | --- | --- | --- | --- |
| `mutantLIFO` | 353 bytes, 19 ops | not recorded | 38 bytes, 4 ops | 3 ops |
| `mutantSplitDequeue` | 363 bytes, 18 ops | 208 bytes, 15 ops | 236 bytes, 13 ops | 6 ops (`duplicate-dequeue`) |

v0.3.0 decodes seed 1's random inputs differently, so its first failing
case is not the one v0.2.0 shrank. Over seeds 1 to 10, v0.3.0 shrinks
`mutantSplitDequeue` to between 4 and 13 ops (median 8.5).

Two limits remain, and both are in fuzztape's shrinker rather than this
harness:

- **Op count.** Each `step` draws an index into the parked goroutines.
  Deleting an earlier spawn shifts every later index, so deleting one
  op usually changes the schedule and the failure goes away. fuzztape
  deletes one op at a time. A budget-free shrinker written to measure
  this removed only one op from the 13-op input that way. When it could
  also delete runs of up to four consecutive ops, it reached 6 ops and
  13 bytes, the size of `duplicate-dequeue`.
- **Bytes.** A random byte of 4 or more makes `IntN` read 8 more bytes,
  so almost every decision in a random input takes 9 bytes. The
  shrinker never tries replacing those 9 bytes with the equivalent
  1-byte form. The budget-free shrinker, given that pass, took the
  236-byte input to 28 bytes.

Three harness changes were measured over seeds 1 to 10 and rejected,
because none improved the results:

- dropping the yields before `mu`;
- additionally recording a call's start when it is spawned, not when
  first released (no change for `mutantSplitDequeue`, somewhat worse for
  `mutantLIFO`);
- replacing `When` gates with `Reject`, so the op choice stops depending
  on scheduler state.

</Accordion>

## Not tested

The controlled schedules exercise only the queue's explicit yield
points. A clean `-race` run under `sched` proves nothing, because
`sched` synchronizes every step. `TestQueueConcurrent` therefore runs
unscheduled goroutines, and checks that every accepted item is consumed
exactly once. Run it under `-race`. Nothing here covers other queue
designs, larger capacities, blocking calls, cancellation, fairness, or
throughput.

## Run

From the module root (`fuzztape v0.4.0`):

```sh
go test -race -count=1 ./workqueue
go test -count=5 ./workqueue -run '^TestWorkqueue(Seeds|Canary)$' -v
go test ./workqueue -run '^$' -fuzz '^FuzzWorkqueue$' -fuzztime=5s -parallel=1
```

On `fuzztape v0.4.0`, `linear.Op.Done(out)` no longer takes `*History`,
`TestWorkqueue` uses `stats.Report.Check`, and `canary_test.go` uses
`internal/canarytest` (`Discover`, `HasShape`, and dual-`Exec` so every
shrunk mutant failure is also proven to pass the fixed queue):

```text
canary_test.go:174: shrunk to 38 bytes, 4 ops: ["enqueue(1)" "enqueue(0)" "dequeue" "enqueue(0)"]
canary_test.go:174: shrunk to 236 bytes, 13 ops: ["enqueue(0)" "step" "settle" "enqueue(2)" "step" "step" "enqueue(5)" "step" "step" "dequeue" "step" "dequeue" "settle"]
```

`TestWorkqueue` replays the seeds, runs 300 random cases, and uses
`stats.Report.Check` to fail if any op never ran. `TestWorkqueueCorpusAudit`
runs `corpus.Audit` on `testdata/fuzz/FuzzWorkqueue`.
