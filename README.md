---
title: Stateful fuzzing in Go
description: Shrink a cache failure to three operations and replay the same input in a Go test and a fuzz target.
---

![Fuzztape](docs/assets/brand/signature-cobalt.svg)

Fuzztape turns bytes into calls on your Go code. You define the operations and
a rule that should hold after each one. When the rule breaks, `go test` shrinks
the sequence and saves it for the next run.

**[Write your first test](docs/quickstart.md)** · [Field guide](docs/field-guide/01-four-op-bug.md) · [Examples](#examples) · [API reference](docs/api-reference.md) · [Agent cheat sheet](docs/cheat-sheet.md)

## Why did the cache lose a fresh entry?

Run this from the [examples checkout](docs/quickstart.md#use-the-examples-checkout).
The test checks both a deliberately faulty cache and its repair.

```sh
go test -count=1 -v ./ttlcache -run '^TestShrinkRefresh$'
```

```text
94 → 26 bytes: put("a", "", 1), put("a", "", 2), advance(1)
```

| At tick | Call | Deadline for a | What the faulty cache does |
| --- | --- | --- | --- |
| 0 | `put("a", "", 1)` | 1 | Queues a timer. |
| 0 | `put("a", "", 2)` | 2 | Queues another timer. |
| 1 | `advance(1)` | 2 | Fires the first timer and deletes the new entry. |

The test **passes** when only the faulty cache loses the key.
[Replay the three calls](docs/replay.md) or [write a smaller cache from scratch](docs/quickstart.md).

## One machine, two entry points

The quickstart names its machine `FuzzCache`. Both functions read saved
inputs from `testdata/fuzz/FuzzCache/`.

```go
func TestCache(t *testing.T) { cacheMachine.Run(t, 500) }
func FuzzCache(f *testing.F) { cacheMachine.Fuzz(f) }
```

Run `TestCache` for a bounded search. Run `FuzzCache` with `go test -fuzz`
to let Go use coverage to choose new inputs. [Compare testing tools](docs/compare.md).

## Examples

| What can go wrong? | Start here |
| --- | --- |
| A retry sends bytes twice | [Partial writes](framedstream/README.md) · [Network faults](netframe/README.md) |
| A transfer creates money | [Ledger](transferledger/README.md) · [Checkout](fullstackshop/README.md) |
| A crash loses durable data | [Write-ahead log](walstore/README.md) |
| Old state survives a change | [Cache](ttlcache/README.md) · [HTTP notes](httpapi/README.md) |
| A request consumes too much | [Allocation bounds](boundedrecord/README.md) · [Resource leaks](leasepool/README.md) |
| Two callers disagree | [Queue](workqueue/README.md) · [Log reset](walreset/README.md) · [Snapshot cache](cachedstore/README.md) |
| A branch lives outside Go | [C and native coverage](docs/fuzzing-c-libraries.md) |
| A test needs a driver | [Experimental packages](docs/exp/README.md) |

## Contributing

See the [writing guide](docs/style.md) and [Fuzztape source](https://github.com/tmc/fuzztape).
