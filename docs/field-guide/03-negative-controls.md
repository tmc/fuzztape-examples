---
title: 3. Test the test
description: Distinguish replay, fresh discovery and operation counts by checking a known defect against a clean implementation.
---

A passing cache test has two explanations. Refresh works, or the test
never exercised an old timer. A *negative control* runs the same check
against code with a known defect.

## Ask two questions

```sh
go test -count=1 -v ./ttlcache -run '^TestCache(RefreshReplay|Canary)$'
```

**Can the check detect the defect?** Replay the saved input on both
implementations. Check that the refreshed key disappears in the faulty
cache at the expected step. Verify the repaired cache keeps it.

**Can the generator reach it?** Run the faulty machine in a fresh
directory with no saved seeds. `internal/canarytest.Discover` expects
a child test to exit with status 1 and leave exactly one corpus file.
Decode that file and run it against both implementations.

| Clean | Faulty | Interpretation |
| --- | --- | --- |
| Pass | Expected failure | The tape distinguishes the two. |
| Pass | Pass | Check whether the fault ran and the oracle observed it. |
| Fail | Fail | Investigate the shared setup and the oracle. |
| Fail | Pass | Check which implementation has the switch enabled. |

A panic in setup does not establish an eviction. Check the failure phase
and message as well as the exit status.

## Count what ran

```sh
go test -count=1 -v ./walstore -run '^Test(StatsOpFrequency|CorpusAudit)$'
```

Use `stats.Wrap` to count applied and rejected operations. After the run,
`Report.Check` fails if any operation never applied. A frequency floor
needs a separate assertion. Even a thousand puts cannot establish that
two targeted the same key before a timer fired.

Use `corpus.Audit` to find empty or duplicate decoded sequences. It
leaves the files in place. Before deleting a duplicate, compare the
arguments and failure it preserves. Two calls named `put` can set
different deadlines.

[Previous, design an oracle](02-tautological-models.md) · [Next, control the schedule](04-synctest-dpor.md)
