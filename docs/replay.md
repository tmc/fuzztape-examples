---
title: Shrink and replay a failure
description: "Shrink a saved TTL cache regression with Machine.Shrink, replay its verified ft1_ token against a fix, and check the -fuzztape.report JSONL verdict."
---

This walkthrough uses the examples module on v0.5.0. For the scratch cache,
[run the saved input in CI](ci.md).

A cache refresh should extend a key's lifetime. The [TTL cache example](../ttlcache/README.md)
has a faulty implementation that lets the old timer evict the refreshed
entry. Start with its 94-byte regression, reduce the failure to three
operations with `Machine.Shrink`, and check that the repaired cache handles
them via a verified `ft1_` replay token and `-fuzztape.report` JSONL verdict.

## Shrink the faulty case

Run from the [examples root](quickstart.md#use-the-examples-checkout).

```sh
scratch=$(mktemp -d)
go test -count=1 -v ./ttlcache -run '^TestShrinkRefresh$' > "$scratch/shrink.log"
cat "$scratch/shrink.log"
```

The test passes when it finds a shorter failure. The reduced sequence is:

```text
94 → 26 bytes: put("a", "", 1), put("a", "", 2), advance(1)
```

The second put moves the deadline to tick 2. At tick 1, the old timer
fires. The empty string is a valid cached value, so the oracle checks
presence as well as the value.

`Machine.Shrink` tries smaller inputs without needing a `*testing.T`. Its
predicate keeps a cache mismatch in the check after an advance. The test then
executes the reduced tape on both implementations. Only the faulty one should
fail. The byte count can change as the shrinker evolves.

## Verify the fix

Copy the replay flag from the log, or extract it as below. The guard
prevents a missing token from silently starting a random search.

```sh
token=$(sed -n 's/.*-fuzztape.replay=//p' "$scratch/shrink.log")
(
  test -n "$token" || exit 1
  go test -count=1 -v ./ttlcache -run '^TestReplayRefresh$' \
    -fuzztape.replay="$token" -fuzztape.report="$scratch/verdict.jsonl"
)
cat "$scratch/verdict.jsonl"
```

Look for `replay verified: selected the token's 3 ops` and a JSON line
with `"kind":"pass"`, `"source":"replay"` and `"test":"TestReplayRefresh"`.
The report appends a line on each run. Use an absolute path because Go
starts the test binary in the package directory.

The faulty machine encoded the token with `Machine.EncodeReplayToken` for the
**destination** test. That test runs the fixed implementation with the same op
table. The token checks the test path, the op-table hash, and the selected
operation names (`DecodeReplayToken` decodes it programmatically). The model
checks the cache behavior. A change to argument decoding can preserve all the
names, so keep the argument assertions in `TestCacheRefreshReplay` too.

| What you see | What to check |
| --- | --- |
| `pass` | The fixed machine accepted this input. Run the full suite for other cases. |
| `failure` | Read the failing check and op trace (`Result.Failure` and `Result.Records`). The input still exposes a bug. |
| `rejected` | Check the test name, op order, weights and selection rules before drawing conclusions. |
| `health` | Inspect `failed`, `summary` and any `failures`. A healthy run can emit this record too. |
| No new record | Confirm the test ran. `Machine.Run` reports results. `Machine.Fuzz` does not write these records. |

## Require a verdict in CI

Use a fresh report for each job. Fail on a nonzero test exit, then require
exactly one matching result with `jq`. A test filter that matches nothing
can exit successfully without exercising the input.

```sh
jq -es --arg token "$token" '
  length == 1 and (.[0] |
    .v == 1 and .kind == "pass" and .source == "replay" and
    .test == "TestReplayRefresh" and .token == $token)
' "$scratch/verdict.jsonl"
```

Clean up the temporary directory when done (`rm -rf "$scratch"`), and keep
the original corpus file in version control so future test runs exercise the
longer sequence too.
