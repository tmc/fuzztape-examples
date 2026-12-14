---
title: Why is Alice on Bob's page?
description: Click two profiles and deliver the replies in reverse order. Once both requests finish, the profile should match the selection.
---

> [!NOTE]
> **Extension walkthrough:** This page uses `browsertest` from the companion
> [`github.com/tmc/fuzztape-ext`](https://github.com/tmc/fuzztape-ext)
> repository and a local Chromium-family browser (Brave, Chrome, or Chromium).
> For a standalone Go test using only published `fuzztape v0.5.0`, start with
> the [quickstart](quickstart.md).

The second click selects Bob immediately. His reply arrives first, so the
page looks right. Then Alice's reply overwrites his profile.

## Control the order of replies

The experimental `browsertest` driver runs a real browser against a local
Go server. A `Gate` holds profile requests at the server. The tape picks
which request to release. The test waits for the page to process each reply
before continuing.

| Action | Selected | Profile shown |
| --- | --- | --- |
| Click Alice | Alice | Empty |
| Click Bob | Bob | Empty |
| Deliver Bob | Bob | Bob |
| Deliver Alice | Bob | Alice |

Checking after the first click would flag the ordinary delay while a
profile loads. The test compares the two fields only once all pending
requests have settled. The repair numbers each selection and discards a
reply if its number no longer matches the latest one.

## Replay the race

These commands require a [`github.com/tmc/fuzztape-ext`](https://github.com/tmc/fuzztape-ext)
checkout with the `browsertest` module and Brave, Chrome, or Chromium.
The [public quickstart](quickstart.md) needs neither checkout.

From the `fuzztape-ext` root, run the faulty page. Expect the test to fail.

```sh
unset FUZZTAPE_BROWSER_SEEDS
FUZZTAPE_BROWSER_CHILD=buggy FUZZTAPE_BROWSER_CASES=25 \
  go test -count=1 -v ./browsertest -run '^TestStaleResponseRace$' -fuzztape.seed=1
```

The original failure showed Carol with Alice selected. Shrinking reduced
eight operations to the four above in seven bytes. The names changed, but
the last response still overwrote a newer selection.

Copy the value starting with `ft1_` from the printed replay flag. Paste
it at the `read` prompt, then run both commands with the same token.

```sh
read -r token
FUZZTAPE_BROWSER_CHILD=buggy go test -count=1 -v ./browsertest \
  -run '^TestStaleResponseRace$' -fuzztape.replay="${token:?missing replay token}"
FUZZTAPE_BROWSER_CHILD=fixed go test -count=1 -v ./browsertest \
  -run '^TestStaleResponseRace$' -fuzztape.replay="${token:?missing replay token}"
```

In five separate faulty runs, each replay executed once and showed Alice
with Bob selected. The fixed replay executed once and passed.

## When replay runs zero cases

A replay token encodes the full Go test name, including any subtest path,
and rejects a replay invoked under a different test or subtest name before
executing the case. Keep the `-run` target identical between the recording
and replay commands so the token matches.

The gate controls response order. It leaves browser scheduling and
timeouts to the environment. For a different question about a click,
[follow it into the Go handler](webcover.md).
