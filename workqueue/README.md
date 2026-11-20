# Bounded FIFO queue

`workqueue` checks a three-item concurrent FIFO with `sched` and `linear`
from fuzztape v0.2.0. The implementation is a mutex-protected ring.
Enqueue returns false when full; dequeue returns `(0, false)` when empty.
Zero and duplicate integers are valid items. The types are private because
the package is a testing example.

The reference state stores items in logical FIFO order in a comparable
three-element array, with a length. It shifts on dequeue, independently
of the implementation's ring indices. The sequential specification checks
both the returned value and success flag. `linear` searches for a legal
ordering that respects calls that completed before later calls began.
After every machine op, `Check` also asserts structural ring invariants
(`0 <= n <= capacity`, `0 <= head < capacity`, and zeroed unused slots).

## Planted mutants

The package includes two mutex-protected, data-race-free mutants:

1. **`mutantLIFO`**: removes the newest occupied slot instead of the head.
   This bug also occurs sequentially; the retained schedule uses an
   overlapping history to show why only some reorderings are allowed.
2. **`mutantSplitDequeue`**: reads the head value under `mu`, releases `mu`,
   yields, and removes the head in a second critical section. It passes
   every single-threaded case in `TestQueueSplitDequeueSequential`, and never
   triggers `-race`, yet fails under concurrent interleaving when two
   dequeues observe the same head item. `sched` + `linear` organically
   discover and shrink this violation.

## Retained schedule

`testdata/fuzz/FuzzWorkqueue/fifo-order` is a textual Go fuzz seed encoding
a deliberately constructed 29-byte tape. Its ten machine operations do the
following:

1. Enqueue 1 and `settle` it to completion.
2. Enqueue 2; step once to reach its pre-lock yield.
3. Start a dequeue; step once to reach its pre-lock yield.
4. Step enqueue 2 through its lock and post-unlock yield to completion,
   then step the dequeue through its lock and post-unlock yield to completion.

The history is enqueue(1) `[0,1)`, enqueue(2) `[2,4)`, and dequeue `[3,5)`.
The last two calls overlap. The dequeue must return 1 whether it is
ordered before or after enqueue(2), because enqueue(1) completed before
either began. The fixed replay checks the exact completed history and
scheduler release sequence.

Workers yield both before taking `mu` and after releasing `mu`, exercising
both pre-effect and post-effect overlap. The harness waits for each new
worker to park before starting another, making the initial parked order
stable. Cleanup settles every worker before checking the history and
requires every started call to have completed.

## Run

From the module root:

```sh
go test -count=1 ./workqueue
go test -race -count=1 ./workqueue
go test -count=1 ./workqueue -run '^TestWorkqueue(FIFOReplay|Canary|CorpusAudit)$' -v
go test ./workqueue -run '^$' -fuzz '^FuzzWorkqueue$' -fuzztime=5s -parallel=1
```

`TestWorkqueue` replays the corpus, runs 300 generated cases, wraps the ops
with `stats.Wrap`, and asserts every operation executed. `TestWorkqueueCanary`
runs three isolated `t.TempDir()` subprocesses (never writing to the fixed
corpus):

- `replay_lifo`: replays the retained `fifo-order` seed against `mutantLIFO`
  and checks the exact diagnostic and mutant history.
- `discover_lifo`: runs `Machine.Run` with `Name: ""` and a pinned seed to
  prove organic discovery and shrinking of `mutantLIFO`.
- `discover_split_dequeue`: runs `Machine.Run` with `Name: ""` and a pinned
  seed to prove organic discovery and shrinking of the concurrency-only
  `mutantSplitDequeue`.

## Bounds

Each tape starts at most 12 queue calls and decodes at most 64 machine
operations (`enqueue:1`, `dequeue:1`, `step:4`, `settle:1`), producing a mix
of completed sequential epochs and tight concurrent overlaps. Generated
values are in `0..7`. Empty inputs are legal no-op cases; the retained
regression separately requires meaningful completed work.

The focused tests cover empty/full results, rejected writes, FIFO drains,
wraparound, zero/duplicate values, and sequential equivalence of
`mutantSplitDequeue`. An ordinary goroutine test checks that accepted items
are consumed exactly once; run it under the race detector as above.
Controlled schedules exercise the explicit yield points and do not establish
correctness for other queue designs, larger capacities, blocking operations,
cancellation, fairness, or throughput.
