---
title: How Fuzztape works
description: Learn how a tape drives a state machine, how checks find faults, and how failures become small replayable tests.
---

Fuzztape separates **what your system may do** from **how test cases are
chosen**. You describe a state machine in Go. A tape supplies the choices.
The same description can run as a bounded test, a Go fuzz target, or a replay.

## The tape

A tape is a byte slice with a read position. Generators interpret its bytes as
operation choices, integers, strings, durations, or values from a list.

```go
key := fuzztape.Pick(t.Tape, []string{"a", "b"})
ttl := fuzztape.IntRange(1, 4)(t.Tape)
```

The tape records choices rather than Go values. That makes a case compact and
lets Go's fuzzing engine mutate it. It also means the decoder is part of the
test: changing the order or meaning of draws can change an old corpus entry.

## The machine

A `Machine[S]` defines the lifecycle of one case.

```go
var cacheMachine = fuzztape.Machine[*state]{
	Name: "FuzzCache",
	Init: newState,
	Ops: []fuzztape.Op[*state]{
		putOp,
		tickOp,
	},
	Check: checkState,
}
```

`Init` returns fresh state. The machine repeatedly selects an enabled
operation, lets it draw arguments, applies it, and calls `Check`. Execution
stops when the tape ends, the operation limit is reached, or the test reports
a failure.

Operations may be disabled when they do not apply. Prefer an explicit
precondition or `OpOver` for choices derived from current state. Rejecting
after mutation cannot undo the mutation.

## The oracle

The check is the part that knows right from wrong. Common forms include:

- an invariant, such as total money never changing;
- a reference model, such as a map standing in for a cache;
- an outcome comparison between two implementations;
- a resource budget that must return to zero;
- a sequential rule checked against a concurrent history.

A strong oracle observes behavior independently of the implementation under
test. If the model repeats the same mistake, both sides can agree and the test
will pass. The [field guide](field-guide/02-tautological-models.md) shows how
to avoid that false green.

## Search

`Machine.Run` and `Machine.Fuzz` use the same operations and checks but choose
inputs differently.

| Entry point | Input source | Best use |
| --- | --- | --- |
| `Run(t, n)` | Saved seeds, then `n` generated cases | Bounded tests and repeatable CI runs |
| `Fuzz(f)` | Saved seeds, then Go's fuzzing engine | Coverage-guided searches |
| `Replay(t, data)` | One supplied tape | A specific regression or diagnostic run |
| `Exec(data)` | One supplied tape, returned as a result | Tools and custom test harnesses |

An integer `-fuzztape.seed` repeats the generated search. A corpus file keeps
one exact tape. Use the seed to investigate a run and the file to preserve a
failure.

## Shrinking

The first failing tape may contain unrelated calls. Fuzztape records operation
boundaries, then tries to remove operations and simplify their bytes while
preserving the failure. A useful shrink has two properties:

1. the smaller tape still reaches the same kind of failure;
2. its decoded calls make the cause easier to understand.

Shrinking cannot decide whether two different error messages represent the
same bug unless the failure predicate says so. Check the final trace before
treating it as a regression.

## Corpus and replay

The machine name is also the Go fuzz target name. A machine named `FuzzCache`
uses `testdata/fuzz/FuzzCache/`. Keeping that name stable lets the bounded test
and fuzz target share saved inputs.

```text
testdata/fuzz/FuzzCache/
└── fuzztape-d4ce9aa2142381c
```

The file preserves bytes, not a source-level call list. For a durable test,
keep the harness stable or translate the final trace into a direct regression
test. [Replay a saved failure](replay.md) explains the CI checks that prove a
corpus file still follows the intended path.

## The complete loop

```text
model operations
      |
      v
generate or mutate a tape
      |
      v
apply calls and check observations
      |
      +---- pass ----> try another tape
      |
      +---- fail ----> shrink ----> save ----> replay in CI
```

The result is ordinary Go test code plus a small input file. Start with the
[cache quickstart](quickstart.md), then use the
[examples by problem](../README.md#examples-by-problem) to find a machine close
to the system you want to test.
