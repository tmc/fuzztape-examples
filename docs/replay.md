---
title: "Preview v0.6.0 — Replay a cache failure"
description: "Shrink a saved TTL cache regression, replay it against a fix and check the JSON verdict."
---

A cache refresh should extend a key's lifetime. The [TTL cache example](../ttlcache/README.md)
has a faulty implementation that lets the old timer evict the refreshed
entry. Start with its 94-byte regression, reduce the failure to three
operations and check that the repaired cache handles them.

The examples pin v0.4.0. This walkthrough needs a local fuzztape checkout
with the v0.6.0 APIs. The `fuzztape_preview` build tag includes the two
extra tests in `ttlcache/replay_test.go`.

## Use the candidate locally

Run the commands in one shell from the root of fuzztape-examples. Set
`candidate` to the absolute path of your candidate checkout. A temporary
workspace selects the library without changing either module's dependencies.

```sh
candidate="$(cd ../fuzztape && pwd)"
examples="$PWD"
scratch=$(mktemp -d)
(cd "$scratch" && GOWORK=off go work init "$examples" "$candidate")
export GOWORK="$scratch/go.work"
go list -m -f '{{.Dir}}' github.com/tmc/fuzztape
```

Check that the printed directory matches the candidate. If you only want
to run the published examples, skip the workspace and run
`GOWORK=off go test ./ttlcache`.

## Shrink the faulty case

```sh
go test -count=1 -tags=fuzztape_preview -v ./ttlcache -run '^TestShrinkRefresh$' > "$scratch/shrink.log"
cat "$scratch/shrink.log"
```

The test passes when it finds a shorter failure. On the candidate the
sequence was

```text
94 → 26 bytes: put("a", "", 1), put("a", "", 2), advance(1)
```

The second put moves the deadline to tick 2. At tick 1, the old timer
fires. The empty string is a valid cached value, so the oracle checks
presence as well as the value.

`Machine.Shrink` tries smaller inputs. Its predicate keeps a cache
mismatch in the check after an advance. The test then executes the
reduced tape on both implementations. Only the faulty one should fail.
The byte count can change as the shrinker evolves.

## Verify the fix

Copy the replay flag from the log, or extract it as below. The guard
prevents a missing token from silently starting a random search.

```sh
token=$(sed -n 's/.*-fuzztape.replay=//p' "$scratch/shrink.log")
(
  test -n "$token" || exit 1
  go test -count=1 -tags=fuzztape_preview -v ./ttlcache -run '^TestReplayRefresh$' \
    -fuzztape.replay="$token" -fuzztape.report="$scratch/verdict.jsonl"
)
cat "$scratch/verdict.jsonl"
```

Look for `replay verified: selected the token's 3 ops` and a JSON line
with `"kind":"pass"`, `"source":"replay"` and `"test":"TestReplayRefresh"`.
The report appends a line on each run. Use an absolute path because Go
starts the test binary in the package directory.

The faulty machine encoded the token for the **destination** test.
That test runs the fixed implementation with the same op table. The
token checks the test path, the table and the selected operation names.
The model checks the cache behavior. A change to argument decoding can
preserve all the names, so keep the argument assertions in
`TestCacheRefreshReplay` too.

| What you see | What to check |
| --- | --- |
| `pass` | The fixed machine accepted this input. Run the full suite for other cases. |
| `failure` | Read the failing check and post-op states. The input still exposes a bug. |
| `rejected` | Check the test name, op order, weights and selection rules before drawing conclusions. |
| No new record | Confirm the test ran. `Run` and `Prop` report results. `Machine.Fuzz` does not write these records. |

## Return to the published dependency

```sh
unset GOWORK
GOWORK=off go test -count=1 ./ttlcache
```

If you had a custom `GOWORK` setting, restore it. The workspace, log and
verdict are in the temporary directory. Keep the original corpus file in
version control so future test runs exercise the longer sequence too.
