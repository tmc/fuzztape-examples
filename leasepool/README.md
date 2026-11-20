# leasepool

A sequential pool lends three reusable resource identities, `0`, `1`, and
`2`. Opening a lease acquires the lowest free identity, calls `onAcquire(id)`,
and then initializes it. Failed initialization must return the acquired
identity via `onRelease(id)`. Closing a lease returns it once, including
when an already-closed lease is closed again after its identity is reused.

Production code (`pool.go`) has no dependency on `fuzztape/budget`. Instead,
`newPool(onAcquire, onRelease)` accepts lifecycle hooks, and the test harness
wires `budget.Ledger.Acquire` and `Release` through those hooks under names
such as `resource/0`.

The machine has six operations:

- `open`: acquires and initializes a lease, verifying exact callback ordering
  (`acquire` then `initialize`), the `id` passed to `initialize(id)`, and
  that the resource is outstanding during initialization.
- `close`: closes a currently live lease via `fuzztape.OpOver`.
- `close_stale`: re-closes an already-closed lease via `fuzztape.OpOver` to
  exercise idempotent close and reuse isolation.
- `fail_acquire`: arms a one-shot acquisition failure (`When: !failAcquire`).
- `fail_init`: arms a one-shot initialization failure (`When: !failInit`).
- `close_all`: closes all retained leases (`When: len(live) > 0`).

Exhaustion invokes neither callback, and an acquisition failure leaves an
armed initialization failure intact. After each operation, `Check` compares
`pool.live()` and fault-arming state against the reference model. At sequence
end, cleanup closes reachable leases and `budget.Ledger.Balanced` checks for
leaks or unmatched releases.

The planted bug (`leakOnInitError`) clears `p.held[id]` on initialization
failure without invoking `onRelease(id)`. The pool's own `live()` view stays
consistent with the reference model, so `Check` passes and
`budget.Ledger.Balanced` is genuinely what catches the leak:

```text
budget: resources outstanding at end of sequence: resource/0 x1
```

All regression seeds live on disk in `testdata/fuzz/FuzzLeasePool/`
(`init-error`, `lifecycle`, `pending-faults`) with no duplicate `f.Add`
calls. `TestLeasePoolCorpusAudit` audits them with `corpus.Audit`, and
`TestLeasePool` wraps the ops with `stats.Wrap` to assert every op runs.

`TestLeasePoolCanary` runs two child-process checks in `t.TempDir()`:

- `replay` replays `testdata/fuzz/FuzzLeasePool/init-error` (`fail_init`,
  `open`) against the mutant and requires the `budget:` diagnostic without
  any `live-resource model` mismatch.
- `discover` runs `Machine.Run` organically (`m.Name = ""`, pinned
  `-fuzztape.seed`) against the mutant and requires that it discovers the
  leak, shrinks it to `fail_init` followed by `open`, and leaves zero files
  in the temp directory.

Run from the module root:

```sh
go test -race -count=1 ./leasepool
go test -count=1 ./leasepool -run '^TestLeasePoolCanary$' -v
go test -count=1 ./leasepool -run '^$' -fuzz '^FuzzLeasePool$' -fuzztime=5s -parallel=1
```

This tests sequential ownership of a fixed set of in-memory identities.
It does not establish concurrent pool safety, real connection cleanup,
throughput, or exhaustive fault coverage.
