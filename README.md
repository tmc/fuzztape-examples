---
title: Stateful testing in Go
description: Find the sequence of calls that breaks your code and keep it as a Go regression test.
---

![Fuzztape](docs/assets/brand/signature-cobalt.svg)

Fuzztape is a Go library for testing what happens **between calls**.
You write the operations and a rule they must preserve. Fuzztape tries
different sequences and reduces a failure to a short example.

**[Write your first test with v0.5.0](docs/quickstart.md)** · [How it works](docs/how-it-works.md) · [Compare tools](docs/compare.md)

## Why did the cache delete a fresh entry?

A key expires at tick 1. Refresh it until tick 2. At tick 1, the old
timer fires and deletes the replacement. Here's the entire failure
after Fuzztape shrinks a 94-byte input.

```text
94 → 26 bytes: put("a", "", 1), put("a", "", 2), advance(1)
```

The [full cache example](ttlcache/README.md) and the smaller
[tutorial cache](docs/quickstart.md) both run on Fuzztape v0.5.0.
Both expose the same mistake. Their input formats and byte counts differ.

## One test, two ways to search

The [quickstart](docs/quickstart.md) builds a smaller version from scratch.
These two functions share its operations, checks and saved inputs.

```go
func TestCache(t *testing.T) { cacheMachine.Run(t, 500) }
func FuzzCache(f *testing.F) { cacheMachine.Fuzz(f) }
```

Run `go test` for saved inputs and 500 generated cases. Run
`go test -fuzz '^FuzzCache$'` to let Go use coverage to guide the search.
Keep a failing input with the fix so the next ordinary test run checks it.

## Examples by problem

The first four examples run from the [repository root](docs/quickstart.md#use-the-examples-checkout)
with published v0.5.0. The C parser has its own module and needs a C compiler.

| What can go wrong? | What to look for |
| --- | --- |
| [A timer deletes a fresh entry](ttlcache/README.md) | Three calls explain a stale deadline. |
| [Half an empty message goes missing](framedstream/README.md) | A write returns both progress and an error. |
| [A write disappears on reopen](walstore/README.md) | A torn record hides a write made after the crash. |
| [Two callers take the same item](workqueue/README.md) | A saved schedule exposes a mistake even with a mutex. |
| [A C parser accepts a bad checksum](docs/native-coverage.md) | A Go reference checks the answer while C coverage guides the search. |

[More examples](docs/more-examples.md) · [Field guide](docs/field-guide/01-four-op-bug.md) · [API reference](docs/api-reference.md)

## Explore an interface

- [Deliver two browser responses out of order](docs/browser.md).
- [Press Escape and see why a terminal dialog stays open](docs/terminal.md).
- [Follow a checkout click to a line of Go](docs/webcover.md).

The site lets you step through recorded runs. Running the underlying
tests requires [experimental packages](docs/exp/README.md) from local checkouts.

## Contributing

See the [writing guide](docs/style.md) and
[Fuzztape source](https://github.com/tmc/fuzztape).
