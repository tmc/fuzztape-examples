---
title: How Fuzztape works
description: Follow one cache failure from seven bytes to three calls and a saved Go regression test.
---

A cache sets a timer for a key, then refreshes the key. Can the old timer
evict the new entry? Fuzztape lets you ask that question after each call
in a generated sequence.

## The tape

A **tape** is a byte slice with a read position. Here's a failing input
from the [quickstart cache](quickstart.md) using the v0.6.0 candidate.
The stable v0.4.0 run saved 48 bytes for the same bug. Each version
has its own decoding rules.

```text
00 00 00   put("a", 1)
00 00 01   put("a", 2)
01         tick()
```

Read the first group from the left. The first zero selects `put`.
The next two bytes supply its arguments. These lines from the quickstart
choose a key and a lifetime in ticks.

```go
key := fuzztape.Pick(t.Tape, []string{"a", "b"})
ttl := fuzztape.IntRange(1, 4)(t.Tape)
```

Zero selects the first key, `"a"`, and the shortest lifetime, one tick.
In the second group the last byte changes to `01`, giving that same key
two ticks. The final `01` starts a new operation, so it selects `tick`.
That operation takes no arguments. All seven bytes are now consumed.

## The machine

A **machine** gives those choices meaning. Its `Init` function creates
a fresh cache and a map of expected deadlines. The two operations in
`Ops` change state. After each applied operation, `Check` compares what
the cache did with what the map predicts.

```text
Call          Clock   Expected deadline   Cache entry
put("a", 1)     0             1           expires at 1
put("a", 2)     0             2           expires at 2
tick()          1             2           missing
```

The cache queued two timers. The first fired at tick 1 and deleted
the key. The map remembers only the latest deadline, so it still expects
the key to exist. This independent check is called an **oracle**.
[Copying the timer logic into the model](field-guide/02-tautological-models.md)
could make the same mistake on both sides.

The repair checks whether the timer's deadline still matches the entry.
Replay the last row with that check in place and the cache keeps the key.

## Search and shrinking

Two entry points run the same machine. Both appear in the quickstart.

```go
func TestCache(t *testing.T) { cacheMachine.Run(t, 500) }
func FuzzCache(f *testing.F) { cacheMachine.Fuzz(f) }
```

- **Bounded search.** In `TestCache`, `Run` checks saved inputs before
  trying up to 500 generated cases. On a generated failure, Fuzztape
  tries to remove whole operations and simplify individual draws.
  In the candidate run it reduced four calls to the three above.
- **Coverage-guided search.** With `go test -fuzz '^FuzzCache$'`, Go
  mutates inputs, follows coverage and minimizes failures. Without
  `-fuzz`, Go still runs the fuzz target on its seeds.

## Corpus and replay

Set `Machine.Name` to `"FuzzCache"` to match the Go fuzz function.
The two names come from different places. Fuzztape uses the field
to locate saved inputs for `Run`. Go uses the function name for `Fuzz`.
With matching names in the same package, both read
`testdata/fuzz/FuzzCache/`.

An integer `-fuzztape.seed` repeats a generated search. A corpus file
preserves one tape. Keep the file with the repair and check that the
same filename appears under both tests in the
[quickstart](quickstart.md).

The file stores bytes. If you change the operation order or how a key
is drawn, verify that the saved case still writes the same key twice
and advances one tick. The [candidate replay guide](replay.md) shows
how to check a replay token and what the test still needs to assert.
