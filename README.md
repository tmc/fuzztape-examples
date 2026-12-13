---
title: Fuzztape
description: Model a system as operations and invariants, then search, shrink, save, and replay the sequences that break it.
---

![Fuzztape](docs/assets/brand/signature-cobalt.svg)

Fuzztape is a Go library for testing systems whose behavior depends on a
sequence of events. Describe the operations a system can perform and the rule
that must remain true. Fuzztape turns bytes into calls, checks the rule after
each call, and shrinks a failure to a short sequence you can keep as a test.

Use it for caches, storage engines, protocols, queues, resource lifecycles,
concurrent histories, and other code where one valid call changes what the
next call may do.

**[See how Fuzztape works](docs/how-it-works.md)** · [Write your first test](docs/quickstart.md) · [Explore examples](#examples-by-problem) · [API reference](docs/api-reference.md)

## From a byte string to a useful failure

A Fuzztape machine has four parts:

1. **State** creates a fresh system for each case.
2. **Operations** decode choices from a byte slice and call the system.
3. **Checks** compare observed behavior with an invariant or reference model.
4. **Entry points** run bounded random cases or register the same machine with
   Go's fuzzing engine.

When a check fails, the operation boundaries give the shrinker more structure
than an opaque byte decoder. A long input can become a trace small enough to
read, review, and replay.

```text
input bytes -> operations -> system under test -> invariant
     |              |                |                |
  saved corpus   short trace     real behavior     pass or fail
```

[Follow one tape through the machine](docs/how-it-works.md).

## One machine, two ways to search

Define a machine once and expose it as both a normal test and a Go fuzz target.
Both entry points read saved inputs from `testdata/fuzz/FuzzCache/`.

```go
func TestCache(t *testing.T) { cacheMachine.Run(t, 500) }
func FuzzCache(f *testing.F) { cacheMachine.Fuzz(f) }
```

The `Run` method performs a bounded, repeatable search that fits an ordinary
test run. The `Fuzz` method lets Go use coverage feedback and parallel workers
for a longer search.
A failure found by either path can become a corpus file used by both.

## What a failure looks like

The cache example refreshes a key, then advances a logical clock. A faulty
timer deletes the refreshed value when the first deadline arrives.

```text
94 -> 26 bytes: put("a", "", 1), put("a", "", 2), advance(1)
```

| At tick | Call | Current deadline | Fault |
| --- | --- | --- | --- |
| 0 | `put("a", "", 1)` | 1 | The cache queues a timer. |
| 0 | `put("a", "", 2)` | 2 | The cache refreshes the entry. |
| 1 | `advance(1)` | 2 | The old timer deletes the new entry. |

The useful result is not only that a property failed. It is the three calls
that explain why. [Build this test](docs/quickstart.md) or
[replay the failure in CI](docs/replay.md).

## Where Fuzztape fits

Fuzztape complements ordinary example tests and Go fuzzing:

| You have | Start with |
| --- | --- |
| One known input and one expected result | A table-driven test |
| A parser or function with a byte-oriented input | A direct Go fuzz target |
| Operations whose valid choices depend on current state | A Fuzztape machine |
| A reference implementation or abstract model | Paired operations with `model` |
| Timers or goroutines that need controlled scheduling | Fuzztape with `testing/synctest` or `sched` |
| A C or Swift component whose counters should guide Go fuzzing | External coverage support |

The machine remains your test code. Fuzztape supplies the tape, execution,
shrinking, corpus, replay, and reporting machinery around it.
[Compare the available tools](docs/compare.md).

## Examples by problem

| What can go wrong? | Start here |
| --- | --- |
| A retry sends bytes twice | [Partial writes](framedstream/README.md) · [Network faults](netframe/README.md) |
| A transfer creates money | [Ledger](transferledger/README.md) · [Checkout](fullstackshop/README.md) |
| A crash loses durable data | [Write-ahead log](walstore/README.md) |
| Old state survives a change | [Cache](ttlcache/README.md) · [HTTP notes](httpapi/README.md) |
| A request consumes too much | [Allocation bounds](boundedrecord/README.md) · [Resource leaks](leasepool/README.md) |
| Two callers disagree | [Queue](workqueue/README.md) · [Log reset](walreset/README.md) · [Snapshot cache](cachedstore/README.md) |
| A branch lives outside Go | [C and native coverage](docs/fuzzing-c-libraries.md) |
| A test needs a specialized driver | [Experimental packages](docs/exp/README.md) |

## Start here

- [Understand tapes, machines, shrinking, and replay](docs/how-it-works.md).
- [Write a complete cache machine](docs/quickstart.md).
- [Learn the traps that make stateful tests pass falsely](docs/field-guide/01-four-op-bug.md).
- [Choose an API or package](docs/api-reference.md).
- [Copy the compact machine template](docs/cheat-sheet.md).

## Contributing

See the [writing guide](docs/style.md) and
[Fuzztape source](https://github.com/tmc/fuzztape).
