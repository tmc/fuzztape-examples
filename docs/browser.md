---
title: Why is Alice on Bob's page?
description: Click two profiles and deliver the replies in reverse order. Once both requests finish, the profile should match the selection.
---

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

These commands require a local `fuzztape-exp` workspace with the
`browsertest` module, a replay-capable core and Brave, Chrome or Chromium.
The recorded run used `fuzztape-exp` at `360af83` and core at `0f5ab129`.
The [public quickstart](quickstart.md) needs neither checkout.

From the workspace root, run the faulty page. Expect the test to fail.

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

A token requires the same full Go test name, including any subtest.
The original wrapper recorded `seed-1` and tried to replay it under
`replay-1`. The token check rejected the name before executing the case.
The commands above use the same top-level test throughout. A local fix
to the wrapper also passed five replays by preserving the original
subtest name in fresh processes.

The gate controls response order. It leaves browser scheduling and
timeouts to the environment. For a different question about a click,
[follow it into the Go handler](webcover.md).
