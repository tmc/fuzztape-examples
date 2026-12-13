---
title: Dequeue one item twice
description: Replay two overlapping calls and use their return values to catch a bug that leaves the queue empty.
---

One worker puts `1` in a queue. Two workers each take out `1`. The queue
ends up empty, exactly as expected. Every access held the mutex. How did
both workers get the same item?

## Replay the two calls

From the [examples root](../docs/quickstart.md#use-the-examples-checkout),
run the saved schedule against both versions of the queue.

```sh
go test -count=1 -v ./workqueue -run '^TestWorkqueueSeeds$/^duplicate-dequeue$'
```

Output excerpt

```text
--- PASS: TestWorkqueueSeeds (0.00s)
    --- PASS: TestWorkqueueSeeds/duplicate-dequeue (0.00s)
```

The test passes when the fixed queue gives the item to one worker and
the checker rejects the planted bug. The faulty method takes the lock
twice, once to read the head and once to remove it. The gap between those
steps is enough.

| Step | Worker B | Worker A | Queue |
| --- | --- | --- | --- |
| 1 | Reads `1`, unlocks and pauses | Waiting to start | `[1]` |
| 2 | Paused | Reads and removes `1`, returns `(1, true)` | Empty |
| 3 | Finds nothing to remove, returns the saved `(1, true)` | Done | Empty |

The fix keeps the lock across the read and removal. Now B removes the
item before pausing and A returns `(0, false)`.

## Put the schedule on the tape

The 12-byte seed in `testdata/fuzz/FuzzWorkqueue/duplicate-dequeue`
makes six choices.

```text
enqueue(1)  settle  dequeue  dequeue  step  step
```

The `settle` operation finishes the enqueue. Each `dequeue` parks a new
goroutine, A first and then B. Both `step` operations select B. The first
starts the call and the second runs it to the next yield. The tape ends
there. Scheduler cleanup runs A to completion before resuming B.

## Check the replies

After all calls finish, `linear.Assert` tries to explain the history
using a simple first-in, first-out queue. If one call finished before
another began, it must come first. Overlapping calls can go in either
order. A history that admits such an order is **linearizable**.

Here the enqueue finished first. Try A before B, then B before A.
Either way, the second worker must find an empty queue. Checking the
return values catches the duplicate even though the queue length and
ring buffer look right.

## Find a schedule from scratch

```sh
go test -count=1 -v ./workqueue -run '^TestWorkqueueCanary$/^split-dequeue$'
```

The canary searches with a fixed seed, shrinks a failing tape and checks
it against both queues. One run shrank to seven operations, including
four scheduling steps. The hand-written replay above takes a different
route to the same bug.

The scheduler controls only explicit yield points. Run
`go test -race ./workqueue -run '^TestQueueConcurrent$'` to exercise the
queue with ordinary goroutines too.

[Learn where to place yield points](../docs/field-guide/04-synctest-dpor.md).
