---
title: Choose a testing tool
description: Decide who generates inputs, how to express a sequence, and what to keep after a failure.
---

Start with the smallest test that can express the failure. If you already
know the three calls that break a cache, write a regression test. If you
want to vary their order, arguments and timing, decide who should choose
each of those things.

| When you need… | Try | How to express the cache test |
| --- | --- | --- |
| Coverage feedback on an existing input format | [Go fuzzing](https://go.dev/doc/security/fuzz/) | Accept bytes in `testing.F` and decode calls in the target. Go manages the corpus and minimizes failures. |
| Generated Go values or a state machine | [rapid](https://pkg.go.dev/pgregory.net/rapid) | Draw lifetimes and use `T.Repeat` to select actions. |
| Explicit generator and shrinker combinations | [gopter](https://pkg.go.dev/github.com/leanovate/gopter) | Define a generator for a sequence of calls and choose how to shrink it. |
| A property testing engine with several language bindings | [Hegel](https://hegel.dev/) | Use `hegel.Draw` in Go to generate a list of updates and check the cache after each. |
| Automated exploration through a browser | [Bombadil](https://antithesishq.github.io/bombadil/browser/1-introduction.html) | Exercise the UI and check what a user sees after a refresh. |
| Fake time and a wait for blocked goroutines | [testing/synctest](https://pkg.go.dev/testing/synctest) | Run the timer in a bubble. Supply the calls yourself. |
| One saved sequence for random tests and Go fuzzing | [Fuzztape](quickstart.md) | Define `put` and `tick` once. Give `Run` and `Fuzz` the same machine and corpus name. |

## What does a tape buy you?

A tape can drive a partial write, a clock tick and a queue operation in
one test. Shrinking can remove entire operations. In return, you own the
decoder. Reordering operations or changing how a lifetime is drawn can
change what a saved file means. [Check the decoded arguments](replay.md)
when upgrading a harness.

For concurrency, `synctest` and Fuzztape work together. A bubble controls
time. [Explicit scheduling points](field-guide/04-synctest-dpor.md) give
the tape a choice of which worker to release.

## Can I keep a failure without Fuzztape?

Yes. Translate the short trace into calls on the real API and assert the
observable result. A test emitted by `repro.WriteFile` still calls the
machine, so keep its harness if you choose that route.
