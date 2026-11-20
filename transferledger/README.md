# transferledger

This example checks atomic account transfers with `fuzztape/model`. The
ledger holds at most four accounts, each with a balance from 0 to 9. Each
tape runs at most 24 operations.

The machine pairs `*ledger` (mutable map) with `*ledgerModel` (value array)
using `model.Pair`, `model.Init`, `model.Op`, and `model.Equal`:

- `create` (`Weight: 1`, `IntRange(-1, 10)`): creates accounts and exercises
  invalid initial balances (`errBalance`) and full-ledger rejections
  (`errFull`).
- `transfer` (`Weight: 4`, account IDs in `[-1, 4]`, amounts in `[-1, 10]`):
  exercises valid moves, zero and self transfers, missing accounts,
  insufficient funds, and capacity rejections.

After every applied operation, `Check` verifies `len(l.accounts) == m.count`,
per-account bounds `[0, 9]`, cumulative balance conservation, and full
snapshot equality (probing `balance(id)` for every ID in `-1..4`) via
`model.Equal`. Because atomicity violations are reported in `Check`, the
failing `transfer` operation always appears in the printed `op sequence`.

The planted bug debits the source before validating the destination. A
transfer to a missing account or to a destination without remaining capacity
returns the expected error after losing the debit, failing both balance
conservation and `model.Equal`.

All regression seeds live on disk in `testdata/fuzz/FuzzTransfers/`
(`missing-destination`, `capacity`, `create-errors`) with no `f.Add` calls,
so `Machine.Run` and `FuzzTransfers` share one corpus. `TestTransfers` wraps
ops with `stats.Wrap` and asserts zero missing ops; `TestTransferCorpusAudit`
verifies zero findings from `corpus.Audit`.

`TestTransferCanary` runs child-process checks in `t.TempDir()`:

- `replay/missing-destination` and `replay/capacity` replay the on-disk
  corpus seeds via `corpus.ReadFile` against the mutant and require the
  conservation failure, `state diverged:`, and full op sequence ending in
  `transfer`.
- `discover` runs `Machine.Run` organically (`m.Name = ""`, pinned
  `-fuzztape.seed`) against the mutant and requires that it discovers the
  bug, shrinks it to `create` followed by `transfer`, and leaves zero files
  in the temp directory.

Run from the module root:

```sh
go test -race -count=1 ./transferledger
go test -count=1 -run='^TestTransferCanary$' -v ./transferledger
go test -run='^$' -fuzz='^FuzzTransfers$' -fuzztime=5s -parallel=1 ./transferledger
```

This sequential, in-memory example does not test persistence, concurrent
transfers, or real payment systems.
