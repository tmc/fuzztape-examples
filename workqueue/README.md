---
title: Check concurrent FIFO calls
description: "Two dequeues cannot both claim the only item in a queue."
---

Two dequeues cannot both claim the only item in a queue. The `workqueue` test uses `linear.Assert`.

## Run the test

From the [examples root](../docs/quickstart.md#use-the-examples-checkout), run the following command.

```sh
go test -count=1 -v ./workqueue -run '^TestWorkqueueSeeds$'
```

Output excerpt from Go 1.26.3 on macOS arm64.

```text
--- PASS: TestWorkqueueSeeds (0.00s)
```

Check whether any sequential FIFO history explains the replies. A final length of zero alone misses duplicate returns.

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

## Not tested

The controlled schedules exercise only the queue's explicit yield
points. A clean `-race` run under `sched` proves nothing, because
`sched` synchronizes every step. `TestQueueConcurrent` therefore runs
unscheduled goroutines, and checks that every accepted item is consumed
exactly once. Run it under `-race`. Nothing here covers other queue
designs, larger capacities, blocking calls, cancellation, fairness, or
throughput.

[Next, catch a stale checkpoint](../walreset/README.md)
