---
title: leasepool — Resource Leaks
description: "Sequential resource lease pool tested for leak freedom with fuzztape/budget.Ledger and lifecycle hooks."
---

## Contract

A sequential pool lends three reusable resource identities, `0`, `1`, and
`2`. Opening a lease takes the lowest free identity, calls `acquire`,
marks the identity held, calls `onAcquire(id)`, and then calls
`initialize(id)`. If initialization fails, the pool must give the identity
back through `onRelease(id)`. Closing a lease releases it once; closing it
again succeeds and does nothing, even after its identity has been reused.
An exhausted pool calls neither callback, and a failed `acquire` skips
`initialize`.

## Hooks, not dependencies

`pool.go` imports only `errors` and `fmt`. `newPool(onAcquire, onRelease)`
takes lifecycle hooks, and the tests wire `budget.Ledger.Acquire` and
`Release` through them under names such as `resource/0`. The production
code needs no fuzztape import to be checked for leaks.

## Model and oracle

`liveModel` predicts each `open` from the ops alone: the identity it
returns, its error, and the callbacks it makes. The `open` op checks the
callback order, the `id` passed to `initialize`, and that the resource is
outstanding in the ledger during initialization. After every op, `Check`
compares `pool.live()` and the armed faults with the model. At the end of
the sequence, a cleanup closes every lease still reachable and
`budget.Ledger.Check` (formerly `Balanced` in v0.3.0) reports anything still
outstanding, or released without being acquired. Negative-control canaries
live in `canary_test.go` using `internal/canarytest`.

## Ops

- `open`: opens a lease and checks it against the model.
- `close`: closes a live lease, chosen with `fuzztape.OpOver`.
- `close_stale`: closes an already closed lease again (`OpOver`), testing
  idempotent close and isolation from the identity's next owner.
- `fail_acquire` (`When: !failAcquire`): arms a one-shot acquire failure.
- `fail_init` (`When: !failInit`): arms a one-shot initialize failure.
- `close_all` (`When: len(live) > 0`): closes every retained lease.

`TestLeasePool` wraps the ops with `stats.Wrap` and fails if any never
runs.

## Corpus

The seeds in `testdata/fuzz/FuzzLeasePool/` are shared by `Machine.Run`
and `FuzzLeasePool`. `TestLeasePoolRegression` executes each with
`Machine.Exec` against the fixed pool and pins its op sequence:

- `init-error`: `fail_init`, `open`.
- `lifecycle`: both faults, reuse, `close`, `close_stale`, and
  `close_all` (12 ops).
- `pending-faults`: both faults armed while the pool is exhausted, then
  consumed one at a time (11 ops).

For the two longer seeds it also requires a ledger peak of 1 for every
identity. `TestLeasePoolCorpusAudit` requires zero `corpus.Audit`
findings.

## Planted bug

With `leakOnInitError` set, a failed initialization clears `held[id]`
without calling `onRelease(id)`. The pool's own `live()` stays consistent
with the model, so every `Check` passes. Only the ledger sees the leak.

`TestLeasePoolCanary` asserts on `Machine.Exec` results, not log text. For
each failing input it requires a failure in the `cleanup` phase (so no
`Check` failed first), an empty `pool.live()`, and `resource/0`
outstanding once in the ledger. The fixed pool must pass the same input.

- `replay` runs the `init-error` seed against the mutant.
- `discover` reruns the test binary in `t.TempDir()` with
  `-fuzztape.seed=1`, where `Machine.Run` finds the leak in random inputs,
  shrinks it, and saves it under the child's `testdata/fuzz/FuzzLeasePool/`.
  The parent requires that this saved seed is the only file written, then
  executes it and requires the ops `fail_init`, `open`.

With `-fuzztape.seed=1`, the first random case (353 bytes, 27 ops) leaks
`resource/0` twice. It shrinks to 10 bytes:

```text
shrunk to 10 bytes: ["fail_init" "open"]: budget: resources outstanding at end of sequence: resource/0 x1
```

The committed `init-error` seed is the same sequence in 2 bytes. The
shrunk input is longer because the first op selector reads a whole
`uint64`, and value bisection lowers bytes but does not shorten that
read.

## Run

From the module root (`fuzztape v0.4.0`):

```sh
go test -race -count=1 ./leasepool
go test -count=1 ./leasepool -run '^TestLeasePoolCanary$' -v
go test -count=1 ./leasepool -run '^$' -fuzz '^FuzzLeasePool$' -fuzztime=5s -parallel=1
```

Measured output on `fuzztape v0.4.0`:

```text
canary_test.go:96: shrunk to 10 bytes: ["fail_init" "open"]: budget: resources outstanding at end of sequence: resource/0 x1
```

## Limits

This tests sequential ownership of a fixed set of in-memory identities.
It does not test concurrent use, real connection cleanup, throughput, or
faults other than one failed acquire and one failed initialize at a time.
