---
title: "02. Non-Tautological Oracles"
description: "How to write non-tautological oracles: crash-prefix recovery in walstore and balance conservation in transferledger versus twin implementations that mirror SUT bugs."
---

The fastest way to waste a stateful fuzzer is to write a reference model that reimplements the system under test line-for-line. If both the store and the model check the same conditions in the same order and mutate the same data structures, they will share the same blind spots and pass together on broken code.

A useful oracle states the contract at a higher level of abstraction than the implementation, or uses a simpler representation that cannot fail in the same way.

## Crash recovery: why equal is false-red and subset is false-green

In [`walstore`](../../walstore/README.md), `Put` and `Delete` return once a record is written to the volume, not once it is fsynced. After a crash, `Open` has no single correct state. Two tempting oracles both get this wrong:

| Oracle after crash | Failure mode | What happens |
| --- | --- | --- |
| `maps.Equal(got, live)` | False red | Rejects legal recoveries that lost unsynced writes |
| `isSubset(got, live)` | False green | Accepts a log with a hole in the middle (`skip-tail-truncate` passes) |
| Prefix of unsynced mutations | Exact contract | Accepts only `synced` plus `pending[:k]` for some `k` |

`logModel` in [`walstore/machine_test.go`](https://github.com/tmc/fuzztape-examples/blob/main/walstore/machine_test.go) stores three fields: `live`, `synced`, and `pending []mutation`. It knows nothing about segments, varints, checksums, or file offsets. On `crash`, `recover` checks every legal prefix and advances the model to the one the store actually recovered:

```go
func (m *logModel) recover(t *fuzztape.T, got map[string]string) {
	want := maps.Clone(m.synced)
	for k := 0; k <= len(m.pending); k++ {
		if k > 0 {
			m.pending[k-1].apply(want)
		}
		if maps.Equal(got, want) {
			m.live, m.synced, m.pending = want, maps.Clone(want), nil
			return
		}
	}
	t.Fatalf("recovered contents match no prefix of the log:\n\tgot      %v\n\tdurable  %v\n\tunsynced %v",
		sorted(got), sorted(m.synced), m.pending)
}
```

Because `recover` insists on a contiguous prefix, a record that survived implies every record before it survived too. A torn tail that hides a later `Put`, or an unsynced segment rollover that leaves a hole, matches no prefix and fails immediately.

<Warning>
If your crash oracle only checks that every surviving key was written at some point, it cannot catch lost updates or out-of-order durability. Always test the ordering constraint, not just membership.
</Warning>

## Checking predicates and invariants instead of mirroring code

[`transferledger`](../../transferledger/README.md) shows the same principle on a tiny accounting API. In [`transferledger/ledger.go`](https://github.com/tmc/fuzztape-examples/blob/main/transferledger/ledger.go), the planted bug debits the source account before validating the destination:

```go
if l.buggy {
	// Either destination check below can now reject
	// the transfer after the source has already lost money.
	l.accounts[from] = source - amount
}
destination, ok := l.accounts[to]
if !ok {
	return errAccount
}
if amount > maxBalance-destination {
	return errCapacity
}
```

Notice that `transfer` returns the exact right error (`errAccount` or `errCapacity`). A twin model that copied `ledger.transfer` step-for-step would be at risk of copying the same early mutation or masking it behind error-string checks.

Instead, `ledgerModel` in [`transferledger/machine_test.go`](https://github.com/tmc/fuzztape-examples/blob/main/transferledger/machine_test.go) uses a fixed-size value array (`[maxAccounts]int`) and pure precondition predicates (`canCreate`, `canTransfer`). On rejection, the model touches nothing. Then `Check` runs after every op and enforces a domain invariant that needs no knowledge of how `transfer` is implemented:

```go
Check: func(t *fuzztape.T, p pair) {
	sum := 0
	for id, bal := range p.SUT.accounts {
		if bal < 0 || bal > maxBalance {
			t.Errorf("account %d balance %d out of bounds [0, %d]", id, bal, maxBalance)
		}
		sum += bal
	}
	if sum != p.Model.initialTotal {
		t.Errorf("balance conservation violated: total=%d, want %d", sum, p.Model.initialTotal)
	}
	checkEqual(t, p)
},
```

Money cannot be created or destroyed by a transfer. When `transfer(0, 4, 1)` returns `errAccount` after debiting account `0`, the op result matches (`wantOK == false`), and `Check` immediately reports `balance conservation violated: total=0, want 1`.

## Rules of thumb for non-tautological models

- **Change the representation.** Model a `map` with a `[N]int` array (`transferledger`), a ring buffer with a shifted slice (`workqueue`), or a segmented binary WAL with a slice of logical mutations (`walstore`).
- **Separate preconditions from transitions.** Decide whether an op must succeed before mutating anything.
- **State global invariants.** Conservation laws, monotonicity, and prefix properties catch bugs even when return values look right.

## Further reading

- Ledger model and conservation oracle: [transferledger README](../../transferledger/README.md)
- Previous: [01. The 4-Op Bug No Unit Test Finds](01-four-op-bug.md) | Next: [03. Proving Your Oracle Actually Bites](03-negative-controls.md)
