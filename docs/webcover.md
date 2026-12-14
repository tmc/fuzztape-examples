---
title: Follow a click into Go
description: Trace the Place order button through an HTTP request to the line that records the order, then look up that line in reverse.
---

> [!NOTE]
> **Recorded walkthrough (local workspace prerequisites):** Reproducing this
> run requires [`github.com/tmc/fuzztape-ext`](https://github.com/tmc/fuzztape-ext)
> (`webcover` and `seedcover`), a local browser binary, and unpublished local
> `cdp`/`covutil` checkouts. For a runnable standalone Go test on published
> `fuzztape v0.5.0`, start with the [quickstart](quickstart.md).

Which action covered the checkout handler? The browser saw a confirmation
at step 13. The action that started the request happened one step earlier.

## Read the timeline

These lines come from `testdata/checkout.txt` in the experimental
`webcover` module, starting at line 11.

```text
wait-visible '#place-order'
click '#place-order'
wait-visible '#new-order'
```

In the recorded run, step 12 sent request 9, `POST /api/checkout`.
The handler appended an order at `shop.go:257`. The response arrived
during the wait at step 13. Looking up the Go line points back to the
click at step 12.

All 15 checkout steps completed and all eight assertions passed. The
promotion callback at `app.js:57` remained uncovered. Registering a
callback can run its enclosing code without executing its body.

## Generate a report

This is a local workspace example. The recorded run used Go 1.26.3,
Brave on macOS, `fuzztape-examples` at `1609069`, unreleased core at
`080e686f`, and local `cdp` and `covutil` checkouts alongside the
`webcover` and `seedcover` modules in
[`github.com/tmc/fuzztape-ext`](https://github.com/tmc/fuzztape-ext).
If you have those checkouts, start in `fuzztape-ext/webcover` and check
the paths in `go.work.example`. Use only trusted scripts.

```sh
test -f go.work || cp go.work.example go.work
browser='/Applications/Brave Browser.app/Contents/MacOS/Brave Browser'
tmp=$(mktemp -d)
go build -o "$tmp/webcover" ./cmd/webcover
go build -cover -covermode=atomic \
  -coverpkg=./testdata/shop,github.com/tmc/fuzztape-examples/fullstackshop \
  -o "$tmp/shop" ./testdata/shop
"$tmp/webcover" -server "$tmp/shop" -browser "$browser" \
  -assets testdata/shop -dir "$tmp/run" \
  testdata/browse.txt testdata/add.txt testdata/checkout.txt
report="$tmp/run/report.json"
"$tmp/webcover" -report "$report" -html > "$tmp/timeline.html"
```

Open `timeline.html` in the temporary directory, or query both directions
in the same shell. Line numbers can move between revisions.

```sh
"$tmp/webcover" -report "$report" -step testdata/checkout.txt:12
"$tmp/webcover" -report "$report" -who-hits shop.go:257
"$tmp/webcover" -report "$report" -who-hits app.js:57
```

Across the three scripts, 39 of 40 commands ran and all 21 assertions
passed. A headless run skips the command gated by `[!headless]`.
The browser never loaded `unloaded.js`, and worker coverage began
at attachment. Those gaps limit what the report can tell you.

This report describes a scripted journey. To generate different orders
of events and shrink a failure, [try the profile race](browser.md).
