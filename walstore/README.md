---
title: Recover a log prefix
description: "A crash can discard a suffix of pending records. It must preserve synced writes."
---

A crash can discard a suffix of pending records. It must preserve synced writes. The `walstore` test uses `model.Pair`.

## Run the test

From the [examples root](../docs/quickstart.md#use-the-examples-checkout), run the following command.

```sh
go test -count=1 -v ./walstore -run '^TestCanary$'
```

Output excerpt from Go 1.26.3 on macOS arm64.

```text
--- PASS: TestCanary (0.15s)
```

Follow the second reopen. A write behind a torn record looks fine until replay stops at the tear.

A key-value store backed by a write-ahead log, in the shape of Redis
AOF or Bitcask, and the fuzztape machines that test it. Mutations are
appended to a log kept in fixed-size segments on a `Volume`; the live
keys are held in memory and rebuilt by replaying the log at `Open`.
`MemVolume` is the in-memory volume every test uses.

The git history is the walkthrough. Each bug was introduced by an
ordinary-looking commit, reproduced by a seed the fuzzer shrank, and
fixed by the commit after it:

```sh
git log --reverse -p -- walstore
```

## The contract

`Put` and `Delete` return once the record is on the volume, which is
not the same as durable. `Sync` makes everything written before it
durable. After a crash, `Open` must return the contents as of the last
`Sync` plus some *prefix* of the records written after it, in order.
A record that survived implies every record before it survived too.

A `Put` or `Delete` that reports an error logged nothing, so a retry
does not write the record twice. A partial record left by a short
write is cut away, not left in the middle of the log.

The prefix is the property to test. "The store equals the map" is
too strong: it rejects legal recoveries. "The store holds a subset of
the map" is too weak: it accepts a log with a hole in it, which is
Bug 1 below.

## The oracles

A recovered store has no single correct state. It has one per prefix
of the unsynced records. Two oracles check that set, and each test
uses one of them:

- `logModel` (`machine_test.go`) is a reference map that also keeps
  the contents as of the last `Sync` and the mutations since. After a
  crash, `logModel.recover` tries every prefix and accepts the store's
  contents only if one of them matches. It then advances to that
  state.
- `testdata/WAL.tla` (`spec_test.go`) states the same contract in
  TLA+. `Crash` is `\E n \in 0..Len(pending)`, so the search over
  prefixes is part of the specification. `fuzztape/tlaplus` checks
  each observed `Snapshot` against it in pure Go, inside `go test`.
  The spec's ghost variables (`synced`, `pending`) are reconstructed
  by the checker. The test keeps no model.

## The machines

`storeMachine` (`FuzzStore`, `TestStore`) and `specMachine`
(`FuzzStoreSpec`, `TestStoreSpec`) share their operations. Each case
opens a store with a segment size drawn from 8–48 bytes, so rollover
happens within a few records. Keys come from `a`–`d`, so operations
collide, and values are 0–3 printable ASCII bytes.

| op | what it does |
| --- | --- |
| `put`, `delete`, `get` | the same call on the store and the oracle; results must match |
| `sync` | `Store.Sync`; the oracle marks everything durable |
| `reopen` | `Close`, then `Open` on the same volume; nothing may be lost |
| `delete_live` | `fuzztape.OpOver` over the live keys, so it always deletes a real key (`storeMachine` only) |
| `crash` | cuts every segment with unsynced bytes back to a tape-chosen offset in `[SyncedSize, Size]`, may drop empty unsynced trailing segments, and reopens without closing |

After every op, `storeMachine` compares `Snapshot` with the model,
and `specMachine` steps the TLA+ trace. Both run in a synctest
bubble, which also makes every case a goroutine-leak check.

`faultMachine` (`FuzzFaultStore`, `TestFaultMachine`) adds one-shot
faults to the same operations: `fail_write`, `short_write` and
`fail_read` from `fuzztape/faults`, plus `mid_read`, `fail_sync`,
`fail_append` and `fail_truncate`, which are armed by hand.
`short_write` (`faults.ShortWriteOp`) writes 0–7 bytes of a record of
at least 8 bytes, then returns an error. An error is allowed only when
a fault that was armed actually fired.

`allocMachine` (`TestRecordAllocBudget`) writes record headers that
declare lengths of 1–2 MiB and opens the store under `budget.Alloc`.
Decoding a header must not allocate the length the header claims.

## The planted bugs

Each fixed bug can be switched back on with `SetBugForTest`, from
`export_test.go`. `TestCanary` runs a machine in a child process with
the bug on and a fresh `t.TempDir()` as its working directory. The
machine has to find the bug from random input. The parent reads back
the one corpus file the child saved and checks it with
`Machine.Exec`, without parsing the child's log:

- the child wrote that file and nothing else;
- with the bug on, the input fails on its last op, in the expected
  phase;
- with the bug off, the input passes;
- the op sequence has the shape the bug needs.

| bug flag | what breaks | caught by |
| --- | --- | --- |
| `skip-tail-truncate` | Bug 1: `Open` leaves a torn tail in place, the next append lands behind it, and the open after that loses it | `store-…`, `spec-…` |
| `skip-roll-sync` | rollover seals a segment without syncing it, so a crash can tear a segment that is no longer the last | `store-…`, `spec-…` |
| `skip-short-repair` | Bug 2: a failed append's partial record stays in the log and hides every record after it | `fault-…` |
| `skip-record-len-check` | `logReader` allocates a header's declared length before checking it | `alloc-…` |

## The corpus

| seed | decodes to | with the bug on |
| --- | --- | --- |
| `FuzzStore/corpus-cd50428ab55ad029` | `put crash get reopen put reopen delete` | `skip-tail-truncate`: Check fails after op 5, the second `reopen` |
| `FuzzFaultStore/corpus-d43e68412edd883d` | `short_write delete put reopen` | `skip-short-repair`: Check fails after op 3, the `reopen` |

`TestCorpusAudit` runs `corpus.Audit` and pins each row: the decoded
sequence, a pass on the fixed store, and the failure's phase and op
with the bug on. A seed is only bytes, and its meaning can change
when the machine or fuzztape's decoder changes. Pinning catches a
seed that has quietly stopped reproducing its bug.

The tests also use the corpus in three other ways:

- `TestSpliceCorpusTapes` and `TestSpliceSeeds` cross the two seeds at
  the op boundaries `Machine.Exec`'s `Result.Splits` reports (`splice.Cross`).
- `TestRepro` generates a standalone regression test from a seed
  with `fuzztape/repro` (`repro.Source`, `repro.File`, `repro.WriteFile`,
  and `repro.Test`), then builds and runs it in a scratch module.
- `TestStoreNeverRejects` replays 2,000 random inputs through
  `Machine.Exec` and checks that no op rejects.

## What is not tested

- **Concurrency.** A `Store` is not safe for concurrent use, and no
  test here runs it from two goroutines. `cachedstore` does.
- **Real files.** Every test uses `MemVolume`. Directory fsync,
  rename, and the filesystem's own write ordering are not modeled.
- **Crash shapes.** A crash keeps a byte prefix of each segment's
  unsynced tail. Torn sectors, reordered writes, and bit flips inside
  durable data are not injected, so there is no test for whether
  corruption in the middle of a log is reported or silently skipped.
- **Crashes during a call.** A crash happens between operations,
  never in the middle of a `Put` or `Sync`. The short-write and
  failed-write faults cover the half-written record from the
  caller's side.
- **Model checking.** `fuzztape/tlaplus` checks only the executions
  the fuzzer runs. It does not explore the specification's state space.
  Use TLC when exhaustive exploration of the bounded specification is the
  claim you need.

[Next, release a failed lease](../leasepool/README.md)
