---
title: Refresh a cache entry
description: "A timer for an old value must leave a newer value alone."
---

A timer for an old value must leave a newer value alone. The `ttlcache` test uses `Machine.Exec`.

## Run the test

From the [examples root](../docs/quickstart.md#use-the-examples-checkout), run the following command.

```sh
go test -count=1 -v ./ttlcache -run '^TestCacheRefreshReplay$'
```

Output excerpt from Go 1.26.3 on macOS arm64.

```text
--- PASS: TestCacheRefreshReplay (0.00s)
```

The last get at tick 3 still sees the refreshed value. At tick 4 the same key is absent.

This example uses fuzztape to check a cache whose entries expire on an explicit
`uint64` logical clock. An entry is present only while `now < deadline`; a TTL of
zero leaves it absent immediately.

## Ops

| Operation | Effect |
| --- | --- |
| `put` | Insert or replace a value and its deadline. |
| `update` | Replace a live entry's value and deadline; report whether it existed. |
| `get` | Return the value and whether the key is present. |
| `delete` | Remove a key; deleting an absent key has no effect. |
| `advance` | Move the clock forward and synchronously process all due expirations. |

## Model and oracle

The cache queues expiration events. The independent model stores only the
current value and deadline for each key. After each operation, the oracle checks
that both agree on every key's presence and value, that `pending` holds no due
or past expirations, and that `len(entries)` matches the number of live keys. An
older expiration must not remove a replacement whose deadline has not arrived.

Every operation is built with `fuzztape.NewRecordedOp`, so `Machine.Exec`
reports each call with its drawn arguments, such as `put("a", "x", 2)`, and
the tests compare those calls rather than bare op names.

## Corpus and regression

The fixed cache deletes an entry only if the expiration event still refers to
that entry. The deliberately faulty variant skips this identity check and
deletes whichever entry currently has the same key. An old event can therefore
remove a refreshed value. The constructed regression tape is retained in
[`testdata/fuzz/FuzzCache/refresh`](https://github.com/tmc/fuzztape-examples/blob/main/ttlcache/testdata/fuzz/FuzzCache/refresh). It is 94
bytes and decodes to 12 whole operations ending at clock 4:

| Clock | Operation | Expected state |
| --- | --- | --- |
| 0 | `put("a", "x", 2)` | `a` = `x`, expiring at 2 |
| 1 | `advance(1)` | `a` = `x`, expiring at 2 |
| 1 | `update("a", "y", 3)` | `a` = `y`, expiring at 4 |
| 2 | `advance(1)` | `a` = `y`; the old expiration fires |
| 2 | `get("a")` | `y` |
| 3 | `advance(1)` | `a` = `y` |
| 3 | `get("a")` | `y` |
| 4 | `advance(1)` | `a` expires at its new deadline |
| 4 | `get("a")` | absent |
| 4 | `put("b", "z", 2)` | `b` = `z`, expiring at 6 |
| 4 | `delete("b")` | `b` absent |
| 4 | `get("b")` | absent |

`TestCacheRefreshReplay` runs the fixed cache on the seed with `Machine.Exec`
and requires exactly these calls, the value of `a` and `b` after each one, and
a `Result.Splits` terminal offset at the end of the input, which shows that
no operation decoded from zeros past the end. The seed's byte values decode
the same way under v0.2.0 and v0.3.0.

## Planted bug

`TestCacheCanary` runs the faulty variant two ways. `replay` executes the
seed with `Machine.Exec` and requires the failure in the `Check` phase after
the fourth call, with this message:

```text
cache mismatch after advance(1) at now=2 key="a": got ("", false), want ("y", true)
```

`discover` runs the faulty cache in a fresh temporary directory with
`-fuzztape.seed=1`. The child must fail and write exactly one seed under
`testdata/fuzz/FuzzCache/`. The parent reads that file and checks that the
fixed cache passes while the faulty cache fails after a final advance.
The sequence must include a put followed by a put or update before that
advance. The checked-in corpus stays untouched.

The [v0.6.0 replay guide](../docs/replay.md) shows how to shrink the
retained seed directly and verify the repair with a replay token.

[Next, retry a partial write](../framedstream/README.md)
