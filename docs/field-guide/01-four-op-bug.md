---
title: 1. Lose a write in four calls
description: Follow a torn log record through a crash, a new write and a reopen. See why the last call reveals the loss.
---

A write returns successfully. A read immediately sees the new value.
Then the process reopens the log and the value disappears. Which call
should the test blame?

## Follow the bytes

The [log example](../../walstore/README.md) has a switch that skips
truncation of a torn final record during recovery. The first recovery
looks fine. The next write lands behind bytes that replay cannot cross.

```text
after write       [old record]
after crash       [torn
after new write   [torn [new record]
after reopen      ^ replay stops here
```

A delete writes a record too. Run the spec check with the missing
truncation deliberately enabled.

```sh
go test -count=1 -v ./walstore -run '^TestCanary$/^spec-skip-tail-truncate$'
```

One run reduced the failure to this sequence.

```text
shrunk to 9 bytes, 4 ops: delete, crash, put, reopen
```

| Operation | What to look for |
| --- | --- |
| `delete` | Even a deletion can leave bytes at the end of a segment. |
| `crash` | Recovery ignores an incomplete record. The faulty store leaves those bytes on disk. |
| `put` | The in-memory map and the new write agree. |
| `reopen` | Scanning stops at the damaged record. The map rebuilt from disk lacks the new value. |

The repair belongs in recovery. Truncate to the last complete record
before accepting another write. An assertion immediately after `put`
alone would miss the loss.

## Keep the evidence

A tape records both the operations and choices such as the crash cut.
Deleting a call can change how later choices decode. A shorter failing
tape need not be the shortest possible one.

The saved regression and the fresh search serve different purposes.
Run `go test ./walstore -run '^Test(CorpusAudit|Repro)$'`. The audit
checks the retained sequence against both stores. `TestRepro` uses
`repro.WriteFile` to generate a named Go test that replays the bytes
through the same machine.

[Quickstart](../quickstart.md) · [Next, decide which writes may disappear](02-tautological-models.md)
