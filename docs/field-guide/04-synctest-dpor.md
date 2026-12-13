---
title: 4. Control the schedule
description: Separate virtual time, worker selection and legal histories in a concurrent queue and snapshot cache.
---

Two writers update a store under a mutex. Each publishes a snapshot
after unlocking. All pointer stores are atomic. Can a reader still see
old data?

## Read the history

```text
writer A   write a   copy {a}   unlock                 publish {a}
writer B                               write b
                                       publish {a,b}
reader                                                             get b
```

The reader starts after both writers finish. Both writes must be visible,
yet A replaced B's snapshot. Publishing while holding the write lock
keeps publication in write order.

```sh
go test -count=1 -v ./cachedstore -run '^TestCachedStoreStalePublish$'
go test -count=1 -v ./workqueue -run '^TestWorkqueueSeeds$'
```

The [cache](../../cachedstore/README.md) checks the final snapshot too.
The [queue](../../workqueue/README.md) checks whether two dequeues can
both claim one item.

## Choose what to control

| Question | Tool | Boundary |
| --- | --- | --- |
| When can time advance? | `Machine.Bubble` runs the case in `testing/synctest`. | A virtual clock leaves runnable goroutine order open. |
| Who runs next? | `sched.New` starts workers via `Scheduler.Go`. `Step` releases a parked worker. | Workers must yield or finish. No arbitrary preemption. |
| Could the replies be legal? | `History.Start` and `Op.Done` record intervals. `linear.Assert` tries a sequential model. | The step function defines legality. |

Overlapping calls can take effect in either order. A completed call must
precede one that starts later. This is the real-time constraint in
linearizability. For a pending call, `Op.Expect` describes the result
if it took effect while still allowing it to have had no effect.

## When to enumerate schedules

For a fixed, finite workload, call `sched.Explore` outside a bubble.
It creates fresh state in a bubble per schedule. Start with a nil
dependency function to enumerate all schedules at the chosen yields.
Let `Explore` drive the workers.

For larger workloads, label segments with `YieldAt`. Dynamic partial-order
reduction (DPOR) skips equivalent orderings of independent operations.
The dependency function must be symmetric and deterministic. Mark a pair
dependent if swapping it could change a result, a failure or whether a
worker can run. When uncertain, keep both orders.

Also run ordinary concurrent tests under `-race`. Scheduler handoffs
synchronize the instrumented code and can hide a data race.

[Previous, test the test](03-negative-controls.md) · [Try a log reset](../../walreset/README.md)
