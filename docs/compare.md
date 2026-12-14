---
title: Choose a testing tool
description: Decide who chooses the next action, how you check the result and what you keep when a test fails.
---

**Choose Fuzztape when you want to vary a sequence of Go calls and keep
the failure in Go's fuzz corpus.** A normal test can replay the same input
that a coverage-guided search found. [Try it with a cache](quickstart.md).

If you already know the three calls that break the cache, a regression test
may be enough. Write a key, refresh it, advance one tick and check that
the value survives. What else do you want to vary?

## I want to vary inputs

For a parser that already takes bytes, start with
[Go fuzzing](https://go.dev/doc/security/fuzz/). Go mutates the input,
tracks coverage and minimizes a failure. For a cache, you'd also need
to decide how bytes select calls, keys and lifetimes.

With Fuzztape, you give each call a name and tell it how to draw its
arguments. You can limit deletion to keys that currently exist. During
a bounded run Fuzztape can try deleting a whole call to simplify a failure.
During a Go fuzz campaign Go handles minimization. Both use the
[same decoder](how-it-works.md).

The cost is maintaining that decoder. Changing the order of the operations
can change the meaning of every saved input. Check the decoded arguments
after a change, or turn an important trace into a direct Go regression test.

## I want to describe rules

[Hegel](https://hegel.dev/) supports several languages and
[stateful rules in Go](https://hegel.dev/antithesis/go).
In a test with Hegel for Go v0.10.4, a locked account accepted a second deposit.
The report showed the rule rounds, the expressions that drew the amounts
and a reproduction blob. Here's a summary of the actions the test logged.

```text
open → deposit(10) → lock → deposit(5)
```

Choose Hegel when you want that detail about the generated values.
For a Go project already running `go test -fuzz`, Fuzztape lets you
keep a failing input alongside the target in `testdata/fuzz/`.

Two other Go options are [rapid](https://pkg.go.dev/pgregory.net/rapid)
for drawing values and repeating actions with `T.Repeat`, and
[gopter](https://pkg.go.dev/github.com/leanovate/gopter) for pairing
generators with custom shrinkers.

## I want to test what a user sees

[Bombadil](https://antithesishq.github.io/bombadil/browser/1-introduction.html)
can explore a browser UI from the outside. Its inspector lets you compare
screens before and after a click. It also has an
[experimental terminal driver](https://antithesishq.github.io/bombadil/terminal/1-introduction.html).

Consider a cart that applies the same coupon twice. In a local trial
Bombadil 0.8.1 produced a six-click trace with snapshots. An experimental
Fuzztape harness produced an editable five-click script. Both reproduced
the bug twice in two attempts. Only the Bombadil trace was also tried
against the repair. The searches had different budgets and both reached
their shrink limits, so the click counts tell us little about efficiency.

Choose the test boundary that lets you express the mistake.

- To control which response arrives first, [hold two requests at a Go server](browser.md).
- To check that help closes after `?` and Esc, [inspect the settled terminal screen](terminal.md).
- To find which click reached a line of Go, [trace a scripted checkout](webcover.md).

These three examples use companion drivers from
[`github.com/tmc/fuzztape-ext`](https://github.com/tmc/fuzztape-ext) outside
the core Go library.

## I want to vary timing

Use [testing/synctest](https://pkg.go.dev/testing/synctest) for virtual time
and to wait for goroutines to block. If the failure depends on which worker
runs next, add [explicit scheduling points](field-guide/04-synctest-dpor.md).
The [queue example](../workqueue/README.md) shows why checking the final
queue length misses two callers claiming a single item.
