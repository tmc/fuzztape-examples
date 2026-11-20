# ttlcache

This example uses fuzztape to check a cache whose entries expire on an explicit
`uint64` logical clock. An entry is present only while `now < deadline`; a TTL of
zero leaves it absent immediately.

| Operation | Effect |
| --- | --- |
| `put` | Insert or replace a value and its deadline. |
| `update` | Replace a live entry's value and deadline; report whether it existed. |
| `get` | Return the value and whether the key is present. |
| `delete` | Remove a key; deleting an absent key has no effect. |
| `advance` | Move the clock forward and synchronously process all due expirations. |

The cache queues expiration events. The independent model stores only the
current value and deadline for each key. After each operation, the oracle checks
that both agree on every key's presence and value, that `pending` holds no due
or past expirations, and that `len(entries)` matches the number of live keys. An
older expiration must not remove a replacement whose deadline has not arrived.

The fixed cache deletes an entry only if the expiration event still refers to
that entry. The deliberately faulty variant skips this identity check and
deletes whichever entry currently has the same key. An old event can therefore
remove a refreshed value. The constructed regression tape is retained in
[`testdata/fuzz/FuzzCache/refresh`](testdata/fuzz/FuzzCache/refresh). Its first
four operations reproduce the mistake:

| Clock | Operation | Expected state of `a` |
| --- | --- | --- |
| 0 | `put("a", "x", 2)` | `x`, expiring at 2 |
| 1 | `advance(1)` | `x`, expiring at 2 |
| 1 | `update("a", "y", 3)` | `y`, expiring at 4 |
| 2 | `advance(1)` | `y`, expiring at 4 |

The rest of the tape checks reads before and at the new deadline and exercises
delete. `TestCacheRefreshReplay` requires all 12 operations and a final clock
of 4. `TestCacheCanary` runs the faulty variant in isolated `t.TempDir()`
subprocesses: `replay` checks the exact four-operation trace and mismatch
diagnostic on the retained seed, and `discover` runs `Machine.Run` with
`Name: ""` and a pinned seed to prove organic discovery and shrinking without
writing to the corpus.

```text
cache mismatch after advance(1) at now=2 key="a": got ("", false), want ("y", true)
```

`TestCache`, `TestCacheRefreshReplay`, `TestCacheCorpusAudit`, and `FuzzCache`
use the fixed variant. `TestCache` wraps the operations with `stats.Wrap` and
asserts every operation executed, including live-key updates and empty-string
values.

From the repository root:

```sh
go test -count=1 ./ttlcache
go test -race -count=1 ./ttlcache
go test -count=1 ./ttlcache -run='^TestCache(RefreshReplay|Canary|CorpusAudit)$' -v
go test ./ttlcache -run='^$' -fuzz='^FuzzCache$' -fuzztime=5s -parallel=1
```

`TestCache` runs 500 `Machine.Run` cases (using the default seed behavior; pass
`-fuzztape.seed` to reproduce a specific run). Each case is limited to 128
operations over four keys (`"a"`–`"d"`), values drawn from `""`, `"x"`, `"y"`,
and `"z"`, and TTLs and clock advances from 0 through 8 ticks drawn with
`fuzztape.Duration`. These bounds keep clock arithmetic below overflow and
frequently exercise empty values and same-value refreshes.

All operations are sequential. Replaying the same tape starts the clock at zero
and makes the same explicit advances, so timer delivery and wall-clock sleeps
cannot affect the result. This example checks logical expiry behavior; it does
not exercise concurrent access, operating-system timers, or wall-clock scheduling.
