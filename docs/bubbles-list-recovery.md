---
title: Recover a Bubble Tea list
description: Discover when help can open in bubbles/list, check a broken rule and try autoproj on a four-page paginator.
---

> [!NOTE]
> **Recorded walkthrough (extension + local prototype prerequisites):** The
> `autoproj` paginator tests run from the `autoproj` module in
> [`github.com/tmc/fuzztape-ext`](https://github.com/tmc/fuzztape-ext) on
> published `fuzztape v0.5.0`. The two-region `bubbles/list` experiment uses
> an unpublished local `tuisclearn` prototype and `sc` CLI. For a standalone
> `v0.5.0` test, start with the [quickstart](quickstart.md).

Press `?` while browsing a list and help expands. Press `/` first
and the same key goes to the filter. A planted bug lets help expand
while you type.

## Read two parts of the model

The local `tuisclearn` experiment calls `list.Model.Update` directly.
The adapter reads `FilterState().String()` and `Help.ShowAll` after
each key. The chart tracks both at once.

```text
Active
  Filter    Unfiltered ── / ──▶ Filtering ── Enter with matches ──▶ FilterApplied
  Help      ShortHelp  ◀────── ? outside Filtering ──────▶ FullHelp
```

A **guard** is a condition on a transition. Here the filter state
guards the help key. It also changes what Esc does.

| Starting state | Key | Expected result |
| --- | --- | --- |
| Filtering | `?` | Keep the current help display |
| Filtering | Esc | Return to Unfiltered |
| FilterApplied | Esc | Clear the filter |
| Unfiltered | Esc | Quit |

With seed `20261212`, the learner observed 86,341 transitions in
1,500 cases and found ten combined modes. Separating filter and help produced
a chart with 17 transitions, including the exits to Quit.

## Check the rules against a changed implementation

The original list passed. The checker caught all three planted
changes, covering an empty result, Esc handling and help during
filtering. With the same seed, Fuzztape found the help bug in
seven cases and shrank the failing tape from 29 bytes to six.

**Try an empty list before trusting the chart.** On the 12-item
fixture an empty query always showed 12 items. On an empty list,
`filterLen == 0` and `visibleCount == 0` can both hold. The learned
rules for Enter disagree there. Even 2,000 fresh cases on the
original fixture missed that question.

## Try automatic discovery with autoproj

For a smaller example, start with a four-page paginator.
`autoproj` takes functions to create and update the model. It reads
key bindings, boolean fields, string-valued modes and numeric
context by reflection. You can skip writing a key map or a function
to name each state.

Pages 1 and 2 both look like “middle” on a zero-based paginator.
Pressing Left on page 1 reaches the first page. On page 2 it stays
in the middle. The learner recovers the guard `Page <= 1` for
moving from the middle to the first page.

Run these tests from the `autoproj` module in a
[`github.com/tmc/fuzztape-ext`](https://github.com/tmc/fuzztape-ext)
checkout. That module uses published Fuzztape v0.5.0 without a workspace or
local replacements.

```sh
GOWORK=off go test -v -count=1 . \
  -run '^(ExampleProject|ExampleExtractKeyAlphabet|TestAutoLearnBubblesPaginatorStatechart)$'
GOWORK=off go test -v -count=1 . -run '^TestFailFirstDetectsBrokenGuard$' \
  -fuzztape.seed=20261212
```

The second test should pass because it detects deliberately
corrupted guards in both the list and viewport models.

## Reproduce the local list experiment

The two-region list chart uses an unpublished local `tuisclearn` prototype
with unreleased Fuzztape v0.6.0 code (`080e686fa`). From the
prototype root, point `SC` at the `sc` executable built in the
[lock walkthrough](statechart-learn-walkthrough.md).

```sh
go test -v -count=1 . ./ortho ./oracle ./scjson -fuzztape.seed=20261212
"${SC:?set SC}" validate out/bubbles_list_ortho.scjson
"$SC" mermaid out/bubbles_list_ortho.scjson
```

The validator prints `VALID` when the chart passes the format checks.
Use the mutation tests to check behavior. To check what a user
actually sees, [drive a terminal](terminal.md) and read its screen.
