---
title: Check checkout totals
description: "A checkout token must create at most one order. A discount must leave a nonnegative total."
---

A checkout token must create at most one order. A discount must leave a nonnegative total. The `fullstackshop` test uses `Machine.Run`.

## Run the test

From the [examples root](../docs/quickstart.md#use-the-examples-checkout) with cgo and a C compiler, run the following command.

```sh
go test -count=1 -v ./fullstackshop -run '^TestShopCanaries$'
```

Output excerpt from Go 1.26.3 on macOS arm64.

```text
=== RUN   TestShopCanaries/backend-double-charge
    shop_test.go:132: shrunk 5 bytes: 3 ops
=== RUN   TestShopCanaries/c-discount-overflow
    shop_test.go:145: shrunk 4 bytes: 2 ops
--- PASS: TestShopCanaries (0.15s)
```

The two checks observe different boundaries. Count orders on the server and compare the discount with the subtotal.

## What each layer checks

| Layer | Signal | Failure planted for the example |
| --- | --- | --- |
| Frontend | Browser state and rendered total | Express shipping plus `VIP50` produces a negative display. |
| Go server | Order count for one checkout token | Retrying checkout records a duplicate order. |
| C promotion code | Discount compared with subtotal | `STACK25` returns a discount larger than the cart. |

The `TestShopCanaries` test currently checks the Go and C defects. The browser files
are build-tagged integration points for
[`github.com/tmc/fuzztape-ext/browsertest`](https://github.com/tmc/fuzztape-ext)
and the script runner. Running with `-tags=browserexp` requires a local
`go.work` pointing at a `fuzztape-ext` checkout, and the coverage A/B test
(`TestShopBrowserCoverageABSkeleton`) is still a skipped skeleton. They are
not part of the default test command.

## Browser specifications

The `testdata/shop.txtar` specification requires checkout to reach confirmation within
three actions. `testdata/shop.bombadil.ts` states the related liveness rule
as an implication from review to eventual confirmation. These are different
bounds, so the files should not be treated as output-equivalent controls.

The browser wiring stays behind the `browserexp` build tag while the driver
APIs settle. The ordinary suite still exercises the complete HTTP server and
the C promotion function without a browser dependency.



[More examples](../docs/more-examples.md)
