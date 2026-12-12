---
title: fullstackshop — Browser Specs & Cross-Language Coverage
description: Full-stack Go + JS + C checkout app with planted deep-UI, backend, and C bugs for browserscript, browsercov, and Bombadil comparison.
---

`fullstackshop` is a self-contained checkout application built to exercise **browser specs** (`work/exp-browserscript`), **full-stack coverage-guided search & minimization** (`work/exp-browsercov`), and **cross-language `extcoverage`** across three coverage sources in one app:

| Layer | File | Coverage Source | Planted Bug (`Options`) |
| :--- | :--- | :--- | :--- |
| **Frontend JS** | [app.js](app.js) + [index.html](index.html) | CDP `Profiler.takePreciseCoverage` | `BugDeepUI`: uncaught JS error + `$-5.00` DOM total reachable only via `Add → Shipping(express) → Promo("VIP50") → Review` |
| **Backend Go** | [shop.go](shop.go) | `go build -cover` (`GOCOVERDIR` snapshots) | `BugBackendDoubleCharge`: duplicate `POST /api/checkout` with same token silently records duplicate orders |
| **Foreign C** | [c/promo.c](c/promo.c) | `-fsanitize-coverage=trace-pc-guard` (`extcoverage`) | `BugCDiscountOverflow`: `STACK*` promo on subtotal `>= 10000` returns discount exceeding subtotal |

## Run the Step-1 Go & Canary Tests

With zero external dependencies beyond `github.com/tmc/fuzztape`:

```sh
go test -race -v ./fullstackshop/...
```

`TestShopAPI` passes 200 clean cases; `TestShopCanaries` proves both `BugBackendDoubleCharge` and `BugCDiscountOverflow` fail first and shrink to `<= 3` ops while the clean twin passes.

## Side-by-Side: `browserscript` vs. Bombadil

Both specifications check the exact same invariants against `fullstackshop`: non-negative total in state and DOM (`always`) and checkout confirmation progress (`eventually`).

**`fuzztape-exp/browserscript` ([testdata/shop.txtar](testdata/shop.txtar)):**

```text
action 3 click
action 2 input
action 2 select

always 'window.__shopState && window.__shopState.total_cents >= 0'
always '!document.getElementById("status").textContent.includes("$-")'
eventually within 3 'window.__shopState && window.__shopState.step === "confirmed"'

explore -cases 100 -seed 1
```

**Bombadil ([testdata/shop.bombadil.ts](testdata/shop.bombadil.ts)):**

```ts
export const nonNegativeTotal = always(now(() => totalCents.current >= 0));
export const noNegativeDomTotal = always(now(() => !statusText.current.includes("$-")));
export const reviewConfirms = always(
  now(() => step.current === "review").implies(
    eventually(now(() => step.current === "confirmed"))
  )
);
```

## Wiring the `fuzztape-exp` Branches

[browserscript_test.go](browserscript_test.go) and [browsercov_test.go](browsercov_test.go) are gated behind `//go:build browserexp` so `go test ./...` stays green on `main` with `fuzztape v0.4.0`. Once `work/exp-browserscript` and `work/exp-browsercov` land their APIs, point a local untracked `go.work` at those worktrees and run:

```sh
go test -tags=browserexp -v ./fullstackshop/...
```
