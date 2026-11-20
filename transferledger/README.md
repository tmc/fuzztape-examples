# transferledger

## Contract

A ledger holds at most four accounts, each with a balance from 0 to 9.
`create(balance)` allocates the next account ID or fails with `errBalance`
or `errFull`. `transfer(from, to, amount)` is atomic: it either moves the
whole amount or changes nothing, failing with `errAmount`, `errAccount`,
`errFunds`, or `errCapacity`. Zero and self transfers succeed when the
accounts and funds are valid.

## Model and oracle

The machine pairs `*ledger` (a map) with `*ledgerModel` (a value array)
in a `model.Pair`, built with `model.Init`. Each tape runs at most 24 ops.

Each op draws its argument once, applies it to both sides, and fails if
their results differ. `model.Op` does this but draws its argument
internally, so it cannot record it. The test's `recordedOp` helper does
the same on top of `fuzztape.NewRecordedOp`, so each `Record` from
`Machine.Exec` carries its argument: `transfer(0, -1, 2)`, not just
`transfer`.

After every op, `Check` verifies `len(accounts) == count`, per-account
bounds `[0, 9]`, conservation of the total created balance, and, through
`model.Equal`, a snapshot of `balance(id)` for every ID in `-1..4`.

## Ops

- `create` (weight 1, balance in `[-1, 10]`): valid creates,
  `errBalance`, and `errFull`.
- `transfer` (weight 4, IDs in `[-1, 4]`, amount in `[-1, 10]`): valid,
  zero, and self transfers, missing accounts, insufficient funds, and
  capacity rejections.

`TestTransfers` wraps the ops with `stats.Wrap` and fails if either never
runs.

## Corpus

The seeds in `testdata/fuzz/FuzzTransfers/` are shared by `Machine.Run`
and `FuzzTransfers`. `TestTransferReplay` pins each seed's calls with
their arguments and the model state the fixed ledger ends in, so a
decoding change (such as v0.3.0's `IntN`) that changes a seed's meaning
fails the test:

| Seed | Calls |
|------|-------|
| `missing-destination` | `create(1)`, `transfer(0, 4, 1)` |
| `capacity` | `create(9)`, `create(9)`, `transfer(0, 1, 1)` |
| `create-errors` | `create(-1)`, `create(10)`, `create(0)` … `create(3)`, `create(0)` |

`TestTransferCorpusAudit` requires zero `corpus.Audit` findings.

## Planted bug

With `buggy` set, `transfer` debits the source before checking the
destination. A transfer to a missing account, or to one without room,
returns the right error after losing the debit. The results still match
the model, so the op passes; the next `Check` catches the lost money.

`TestTransferCanary` asserts on `Machine.Exec` results, not log text:

- `replay/missing-destination` and `replay/capacity` run the seeds
  against the mutant and require a `check` failure after the final
  `transfer` with the exact conservation message. The fixed ledger must
  pass the same input.
- `discover` reruns the test binary in `t.TempDir()` with
  `-fuzztape.seed=1`, where `Machine.Run` finds the bug in random inputs,
  shrinks it, and saves it under the child's `testdata/fuzz/FuzzTransfers/`.
  The parent requires that this saved seed is the only file written, then
  executes it and requires the ops `create`, `transfer` and the same
  failure. Arguments are logged, not asserted, so the test does not pin
  the shrinker.

With `-fuzztape.seed=1`, the first random case (353 bytes) fails after 3
ops, `create(9)`, `transfer(1, -1, 8)`, `transfer(0, 2, 2)`, with
`total=7, want 9`. It shrinks to 51 bytes:

```text
shrunk to 51 bytes: ["create(7)" "transfer(0, -1, 2)"]: balance conservation violated: total=5, want 7
```

The arguments come from the test's rendering of `Result.Records`.
`Machine.Run`'s own `op sequence` log prints op names only. The shrunk
input stays at 51 bytes because `Tape.IntN` reads a whole `uint64` for
any selector byte above 3, and value bisection only walks bytes toward
zero; it does not remove the bytes a smaller value no longer needs.

## Run

From the module root:

```sh
go test -race -count=1 ./transferledger
go test -count=1 -run='^TestTransferCanary$' -v ./transferledger
go test -run='^$' -fuzz='^FuzzTransfers$' -fuzztime=5s -parallel=1 ./transferledger
```

## Limits

This is a sequential, in-memory ledger. It does not test persistence,
concurrent transfers, overflow beyond the 0–9 balance range, or real
payment systems.
