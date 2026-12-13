---
title: Shrink a stale timer bug
description: A cache drops a fresh entry one tick early. Reduce twelve calls to three and see why an empty string exposes the bug.
---

Write the same key twice, with the same value. Only the lifetime changes.
When the first timer fires, the second write should still be there.

Run the shrink test from the [examples root](../docs/quickstart.md#use-the-examples-checkout).

```sh
go test -count=1 -v ./ttlcache -run '^TestShrinkRefresh$'
```

One run printed this line, with the source location omitted.

```text
94 → 26 bytes: put("a", "", 1), put("a", "", 2), advance(1)
```

The test passes when it finds a shorter tape that breaks the faulty cache
and passes on the fixed one. The exact size can change as the shrinker evolves.

## Why the empty string matters

Both writes happen at tick 0. The cache queues two timers for `a`.
At tick 1, the first timer deletes whatever has that key. The second
entry should live until tick 2.

| Lookup at tick 1 | Value | Present |
| --- | --- | --- |
| Faulty cache | `""` | `false` |
| Fixed cache | `""` | `true` |

A check that compares only values would pass on both caches. The model
keeps the latest deadline for each key and checks **presence and value**
after every operation. That catches the loss during `advance`, so the
shrinker can drop every explicit `get`.

## Which timer owns the entry?

Every write creates a fresh entry. Each timer remembers a pointer to
the entry that scheduled it. The repair in `cache.go` checks that pointer
before deleting a key when its timer fires.

```go
if c.entries[event.key] == event.entry {
	delete(c.entries, event.key)
}
```

Comparing the two strings here would make the same mistake as the
incomplete check above. Two different entries can hold the same value.

## Keep the longer case too

```sh
go test -count=1 -v ./ttlcache -run '^TestCacheRefreshReplay$'
```

The original `testdata/fuzz/FuzzCache/refresh` tape exercises twelve calls.
An `update` at tick 1 moves the deadline from tick 2 to tick 4. Reads
at ticks 2 and 3 must return `"y"`. At tick 4 the key must be absent.

Each operation uses `NewRecordedOp` to record its arguments.
The replay test checks the decoded calls, the state after each call,
and the final byte offset. That catches a change in how the machine
reads the tape even if the new sequence passes.

[Replay the short case in CI](../docs/replay.md) · [Retry a partial write](../framedstream/README.md)
