# Cached store

`cachedstore` is a concurrent front end over [`walstore.Store`](../walstore)
checked for linearizability with `fuzztape/sched` and `fuzztape/linear`.

Writes take a mutex around the WAL and publish a fresh snapshot map into an
`atomic.Pointer`; reads load the published snapshot lock-free and return
`(value, ok)` so empty string values remain distinct from absent keys.

## What is tested

- **Linearizability (`linear.Assert`)**: Every concurrent history of `put`,
  `delete`, and `get` over four keys (`"a"`–`"d"`) and three values (`""`,
  `"x"`, `"y"`) must admit a sequential order respecting real-time happens-before
  edges.
- **Underlying WAL consistency**: Cleanup drains the scheduler (`Settle`),
  verifies `*store.cache.Load()` equals `store.log.Snapshot()`, checks
  `store.close()`, and reopens the `walstore.MemVolume` with a small
  `SegmentSize` (64 bytes) to confirm multi-segment replay matches the last
  published snapshot.
- **Genuine publication race (`TestCachedStoreCanary`)**: With `racy: true`,
  `mutate` snapshots the log, unlocks the mutex, yields, and then calls
  `cache.Store`. `TestCachedStoreSingleThreadedRacy` proves single-threaded
  callers see no bug; `TestCachedStoreCanary` runs the racy store in an isolated
  child process (`m.Name = ""`, `cmd.Dir = t.TempDir()`) with white-box WAL
  checks disabled so `linear.Assert` organically discovers and shrinks an
  out-of-order publication violation.
- **Harness health**: `TestCachedStoreStats` (`stats.Wrap`) checks every op
  applies without step starvation; `TestCachedStoreCorpusAudit` (`corpus.Audit`)
  keeps `testdata/fuzz/FuzzCachedStore` free of empty or duplicate seeds.

## Run

From the module root:

```sh
go test -race -count=1 ./cachedstore
go test -count=5 ./cachedstore -run '^TestCachedStoreCanary$'
go test ./cachedstore -run '^$' -fuzz '^FuzzCachedStore$' -fuzztime=5s -parallel=1
```

## Bounds

Each run decodes at most 20 ops inside a `testing/synctest` bubble with
`Stall: 15s`, caps parked goroutines at `Parked() < 6`, weights `step` at 7,
and includes `sched.SettleOp` to create real-time epochs so Wing-and-Gong
search stays fast even on unsatisfiable histories. Yield points cover pre-lock
and post-unlock scheduling boundaries only; they do not substitute for `-race`.
