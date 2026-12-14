---
title: Close a stuck help dialog
description: Open help with ? and press Esc. A real terminal test catches the dialog that stays on screen.
---

> [!NOTE]
> **Extension walkthrough:** This page uses `tuitest` from the companion
> [`github.com/tmc/fuzztape-ext`](https://github.com/tmc/fuzztape-ext)
> repository on a host with PTY support. For a standalone Go test using only
> published `fuzztape v0.5.0`, start with the [quickstart](quickstart.md).

The list should be visible again after Esc. A planted bug in this
`tview` application consumes the key but leaves the help dialog open.

## Two keys, one operation

The experimental `tuitest` driver starts the app in an 80 by 24
pseudoterminal and reads the screen through a terminal emulator. After
each key it waits for a quiet interval in the output. The machine checks
the screen after each **operation**.

The operation `help-roundtrip` sends both keys. After `?`, the text
`HELP: press Esc to close` belongs on screen. After Esc, that text must
be gone, and the list must contain `Items` and `alpha`. Grouping the keys
puts the check at the point where the rule applies.

## Find the failure

From a [`github.com/tmc/fuzztape-ext`](https://github.com/tmc/fuzztape-ext)
checkout with the `tuitest` and `tuitest/examples/tviewtest` modules, use a
host with PTY support. For a test using the public release alone, see the
[cache quickstart](quickstart.md).

```sh
pkg=./tuitest/examples/tviewtest
go test -count=1 -v "$pkg" -run '^TestTview(Clean|PlantedBugShrinks)$'
```

Both tests should pass. The clean app passed 20 cases. In all five
searches the wrapper detected the planted bug and the failure shrank to
one operation. Seed 1 reduced two operations to a single byte, `01`,
which selects `help-roundtrip`.

## Inspect the screen yourself

Run the child test directly to see the expected failure and the terminal
screen. Without the environment variable this helper skips.

```sh
FUZZTAPE_TVIEW_SHRINK_BUG=help-stuck go test -count=1 -v "$pkg" \
  -run '^TestTviewShrinkChild$' -fuzztape.seed=1
```

Look for `help modal stuck on screen`. Copy the printed `ft1_` token
and paste it when `read` waits for input. The same test should pass
against the clean app.

```sh
read -r token
FUZZTAPE_TVIEW_SHRINK_BUG=clean go test -count=1 -v "$pkg" \
  -run '^TestTviewShrinkChild$' -fuzztape.replay="${token:?missing replay token}"
```

A quiet terminal can still have work pending. If your app loads data in
the background, wait for a visible completion signal before checking
the result. The [browser race](browser.md) uses a count of finished requests.

If you can call a Bubble Tea model directly, you can also
[learn when the help key should work](bubbles-list-recovery.md)
from changes to the model’s fields.
