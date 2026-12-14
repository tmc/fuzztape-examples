---
title: Experimental tools and drivers
description: Inspect a failure byte by byte, check how often it repeats, or drive a browser, terminal or service from a Go test.
---

The companion repository [`github.com/tmc/fuzztape-ext`](https://github.com/tmc/fuzztape-ext) contains
experimental tools and drivers for Fuzztape. APIs may change or disappear.
Some tools use nested Go modules so heavier dependencies stay isolated.
Check the tool's `go.mod` before running a command. The
[public quickstart](../quickstart.md) works without these tools.

## Inspect a failure offline

From a `github.com/tmc/fuzztape-ext` checkout with Go 1.26, write a new
HTML file with the built-in examples.

```sh
go run ./cmd/fuzztape-view -o review.html
```

Open `review.html` and choose **Cache expiry**. Follow the two writes.
The second moves the deadline to tick 2, but the old timer still fires
at tick 1. Select an operation to see the bytes it consumed.

For your own tests, `fuzztape-view` reads v1 JSONL reports. To inspect
byte ranges, use `tapeview.Write` to save the input and the result of
`Machine.Exec` together. These recordings can contain private data,
including arguments, state and replay tokens. Review them before sharing.

## Drive an interface

- [Release browser replies out of order](../browser.md) with `browsertest.Gate`.
- [Catch a stuck help dialog](../terminal.md) with `tuitest` and a real terminal application.
- [Trace a click to a Go handler](../webcover.md) with `webcover` and a scripted checkout.

A tape repeats the choices you put under test control. External clocks,
browser scheduling and background work can still vary. Wait for an
observable result, then replay the same input against the faulty and
fixed versions.

## Strengthen a test

| Question | Try |
| --- | --- |
| Would my check notice a bug? | Use `mutant.Catch` on a deliberately broken implementation. |
| How often does it reproduce? | Use `flaky.Replay` to count hits. Set a minimum hit rate when shrinking. |
| Does each event match the spec? | Use `statechart.Machine` to compare observations after each event. A missing transition fails the case. |
| Where do I get a first model? | [Learn a lock](../statechart-learn-walkthrough.md) or [recover a Bubble Tea list](../bubbles-list-recovery.md) from observed behavior. |
| Which inputs reach this block? | Record coverage per seed and open the results with `seedcover.LoadCorpus`. |

For more options, see [oracles and core tools](oracles-and-tools.md),
[application and protocol drivers](app-and-cloud-drivers.md) and
[UI, network and GPU drivers](ui-net-and-gpu-drivers.md).
