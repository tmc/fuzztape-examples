---
title: "04. Deterministic Concurrency"
description: "How testing/synctest bubbles, sched.Scheduler, and linear.Assert make concurrent bugs deterministic in walreset, workqueue, and cachedstore — and where the boundary ends."
---

The standard way to test a concurrency bug in Go is to spawn ten goroutines, loop a thousand times, and hope the Go scheduler hits the bad interleaving under `-race`. When it fails in CI, you cannot replay the schedule. When it passes, you learned nothing. And if the bug is a linearizability violation with no data race, `-race` stays silent.

Go's `testing/synctest` combined with `fuzztape`'s `sched.Scheduler` and `linear.Assert` replaces scheduler luck with a choice tape.

## Turning goroutine interleavings into tape bytes

Inside a `synctest` bubble (`Bubble: true` on `fuzztape.Machine`), the runtime knows when every goroutine in the bubble is durably blocked. `sched.Scheduler` uses that to park every spawned goroutine at explicit `Yield()` points and release exactly one parked goroutine per `step` op, indexed in spawn order.

Because the tape chooses which parked goroutine runs next, a concurrent schedule is just bytes. The same seed replays the exact same interleaving on every OS, CPU count, and `-race` configuration.

In [`walreset/walreset.go`](https://github.com/tmc/fuzztape-examples/blob/main/walreset/walreset.go), a model of SQLite's WAL-reset bug yields once in `checkpoint` and once in `write`:

```go
func (s *store) checkpoint() {
	gen := s.generation
	frames := slices.Clone(s.wal)
	s.yield()
	if !s.buggy && gen != s.generation {
		return
	}
	// ... copy frames and advance backfill ...
	s.backfill = len(frames)
}
```

In [`walreset/machine_test.go`](https://github.com/tmc/fuzztape-examples/blob/main/walreset/machine_test.go), a 5-byte seed (`reset-race`) reproduces the stale-checkpoint race deterministically in 3 ops (`write(0)`, `checkpoint`, `step`) and prints the exact schedule: `checkpoint write write checkpoint final-checkpoint final-checkpoint`.

## Checking concurrent histories with `linear.Assert`

Even with deterministic scheduling, a concurrent test needs an oracle that allows valid overlaps. Two concurrent `put` calls may take effect in either order; a `get` that starts strictly after `put(b, "x")` returns may not miss `"x"`.

[`cachedstore`](../../cachedstore/README.md) wraps `walstore.Store` with a mutex for writes and an `atomic.Pointer` snapshot for lock-free reads. The planted bug (`racy: true` in [`cachedstore/cachedstore.go`](https://github.com/tmc/fuzztape-examples/blob/main/cachedstore/cachedstore.go)) publishes the snapshot *after* unlocking:

```go
snap := s.log.Snapshot()
if !s.racy {
	s.cache.Store(&snap)
	s.mu.Unlock()
	s.yield()
	return nil
}
s.mu.Unlock()
s.yield()
s.cache.Store(&snap)
```

This passes `-race` and every single-threaded test (`TestCachedStoreSingleThreadedRacy`). Under concurrency, a slower writer can overwrite `cache` with an older snapshot. In [`cachedstore/machine_test.go`](https://github.com/tmc/fuzztape-examples/blob/main/cachedstore/machine_test.go), each call records its `[start, end)` interval in `linear.History`, and cleanup asserts linearizability against a comparable `[4]cell` sequential specification:

```go
t.Cleanup(func() { linear.Assert(t, s.history, [numKeys]cell{}, step) })
s.sched = sched.New(t)
```

LIFO cleanup order matters: `sched.New` registers `Settle()` *after* `linear.Assert`, so every parked goroutine drains before `linear.Assert` inspects the history. The 17-byte seed `stale-publish` produces a 3-call non-linearizable history every time:

```text
[0, 3) put({Kind:1 Key:0 Value:x}) = {Value: OK:false}
[1, 2) put({Kind:1 Key:1 Value:x}) = {Value: OK:false}
[4, 5) get({Kind:0 Key:1 Value:}) = {Value: OK:false}
```

[`workqueue/machine_test.go`](https://github.com/tmc/fuzztape-examples/blob/main/workqueue/machine_test.go) uses the same pattern on a bounded FIFO ring buffer, catching a split-lock dequeue (`mutantSplitDequeue` in [`workqueue/queue.go`](https://github.com/tmc/fuzztape-examples/blob/main/workqueue/queue.go)) that is also data-race-free under `-race`.

## Honest boundaries: what this does and does not cover

Deterministic scheduling is not magic, and pretending otherwise creates a false sense of security:

- **Explicit yield seams only.** `sched.Scheduler` can only interleave at `Yield()` calls you place in the code or in a test seam (like `queue.yield`). A race hidden between two instructions with no yield point will not be explored.
- **Never yield while holding a mutex.** Parking a goroutine that holds `mu` blocks the next scheduled goroutine on a lock the scheduler cannot release, causing a harness deadlock rather than a SUT bug. Both `cachedstore` and `workqueue` yield only outside `mu`.
- **In-bubble synchronization only.** `testing/synctest` tracks goroutines blocked on Go channels, mutexes, timers, and `sync` primitives inside the bubble. Arbitrary OS sockets, real filesystem I/O, and cgo threads sit outside the bubble and cannot be deterministically scheduled this way.
- **Small concurrency caps.** Wing-and-Gong linearizability search is exponential in concurrent operations. Cap in-flight goroutines (`maxParked = 6` in `cachedstore`, `maxCalls = 12` in `workqueue`) and keep the reference state comparable (fixed-size arrays, not maps) so memoization stays fast.

<Warning>
`Machine.Exec` does not create a `synctest` bubble on its own. When replaying a `Bubble: true` machine directly through `Exec` (for example in seed or canary tests), wrap the call in `synctest.Test` — or use `canarytest.Exec`, which handles it for you.
</Warning>

## Further reading

- WAL-reset model and seeds: [walreset README](../../walreset/README.md)
- Linearizability over `walstore`: [cachedstore README](../../cachedstore/README.md)
- Bounded FIFO oracle tests: [workqueue README](../../workqueue/README.md)
- Previous: [03. Proving Your Oracle Actually Bites](03-negative-controls.md)
