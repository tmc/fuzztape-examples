---
title: 2. Decide what may survive
description: Derive a crash recovery rule from the order of writes and compare it with equality and subset checks.
---

After a crash, several answers can be correct. An *oracle* is the rule
that decides which answers to accept. Copy the store's recovery code
into the oracle and the same mistake can pass on both sides.

## Try three writes

Write `a` and sync. Write `b`, then `c`, without another sync.
Assume distinct keys, one append-only log and a crash that cuts its tail.

```text
durable          pending
   a       |       b       c
           ^       ^       ^
           legal recovery cuts
```

| Recovered keys | Verdict | Reason |
| --- | --- | --- |
| `a` | Accept | Both pending records were lost. |
| `a, b` | Accept | One pending record survived. |
| `a, b, c` | Accept | Both survived. |
| `a, c` | Reject | A tail cut cannot remove the middle record alone. |
| `b, c` | Reject | The synced write is missing. |

Equality with the live map rejects the first two legal outcomes.
A subset check accepts both illegal ones. The useful rule is **a prefix
of mutations after the last sync**.

## Turn the rule into a model

In `walstore/machine_test.go`, `logModel.recover` clones the synced map.
It compares that map with the observed snapshot, then applies pending
mutations in order, comparing again after each one. The first match
becomes the new baseline. With no match, the test fails.

Keep mutations in order even when several address the same key.
For `put(a, 1)`, `delete(a)`, `put(a, 2)`, a set of surviving keys
cannot tell you which value should be present.

```sh
go test -count=1 -v ./walstore -run '^Test(Store|StoreSpec)$'
```

Compare the map model with the [log's spec check](../../walstore/README.md).
For a different way to avoid copying the implementation, the
[ledger](../../transferledger/README.md) checks conservation of money
even when individual balances change.

[Previous, trace a lost write](01-four-op-bug.md) · [Next, test the oracle](03-negative-controls.md)
