---
title: Lose a write on reopen
description: A crash leaves a partial record in a write-ahead log. Find the later write it hides and check recovery with a Go model and a TLA+ spec.
---

A store recovers from a crash and accepts a new write. Close it cleanly,
open it again, and the new value disappears. The crash happened **before**
the write. How could it have lost it?

Run the test from the [examples root](../docs/quickstart.md#use-the-examples-checkout).

```sh
go test -count=1 -v ./walstore -run '^TestCanary$/^spec-skip-tail-truncate$'
```

One run printed this line, with the source location omitted.

```text
shrunk to 9 bytes, 4 ops: delete, crash, put, reopen
```

The test deliberately disables a repair and searches for a failure.
It passes only if the saved tape also passes with the repair enabled.
The exact sequence can vary.

## Why the second open matters

A delete appends a record to the write-ahead log. The crash leaves only
part of that record. Recovery stops at the incomplete record and rebuilds
the right map, but the faulty store leaves the fragment in place.

```text
                         faulty log              fixed log
after recovery           [fragment               empty
after put                [fragment [new record]  [new record]
on clean reopen          scan stops at fragment  new record recovered
```

The fix truncates the log to the last complete record during recovery.
The next append then starts exactly where the next scan expects a record.

## Which losses are legal?

Suppose the store syncs a write to `a`, then writes `b` and `c` in order.
All three keys are distinct. A crash may leave three different results.

| Recovered keys | Verdict |
| --- | --- |
| `a` | Both pending writes were lost. |
| `a, b` | The first pending write survived. |
| `a, b, c` | Both pending writes survived. |
| `a, c` | Failure. The log has a hole where `b` should be. |

Every synced write must survive. The remaining writes may survive in
any **prefix** of their original order. A clean reopen has a stricter
rule. It must retain every successful write, even without a sync.
That is why the last call in the shrunk case settles the question.

## Check the same rule two ways

```sh
go test -count=1 -v ./walstore -run '^Test(Store|StoreSpec)$' -fuzztape.seed=1
```

- `TestStore` keeps a map at the last sync and a list of pending changes.
  After a crash it tries each prefix until it finds a matching snapshot.
- `TestStoreSpec` checks the observed snapshots against `testdata/WAL.tla`.
  Its TLA+ crash rule allows any prefix. The Go checker examines only
  the traces the machine runs.

Each test requests 2,000 generated cases. The tape chooses where to cut
the unsynced bytes in each segment of an in-memory `MemVolume`. Crashes
happen between calls. Testing real filesystem ordering or power loss
during a sync would require a different harness.

## Keep the regression reproducible

```sh
go test -count=1 -v ./walstore -run '^TestCorpusAudit$'
```

The audit replays two committed tapes. It checks the decoded sequence
on the fixed store and the exact failing step with the corresponding
bug enabled.

| Tape | Decoded calls | First failing check |
| --- | --- | --- |
| `FuzzStore/corpus-cd50428ab55ad029` | `put crash get reopen put reopen delete` | Second `reopen` |
| `FuzzFaultStore/corpus-d43e68412edd883d` | `short_write delete put reopen` | Only `reopen` |

The second tape reaches the same problem without a crash. A failed
append leaves part of a delete record behind. The store must cut away
those bytes before it accepts the next write.

To reuse these inputs, see `TestSpliceCorpusTapes` in `splice_test.go`
for crossing tapes at operation boundaries and `TestRepro` in
`corpus_test.go` for generating a Go replay test.

[Design a recovery model](../docs/field-guide/02-tautological-models.md) · [Check a concurrent queue](../workqueue/README.md)
