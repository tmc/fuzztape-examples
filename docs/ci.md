---
title: Keep a regression in CI
description: Check that the repaired v0.4.0 cache replays a saved input through both Go entry points.
---

Finish the [quickstart](quickstart.md) and keep the generated file under
`testdata/fuzz/FuzzCache/` with the fix. Commit it alongside the test,
`go.mod` and `go.sum`. A fresh checkout then needs only Go.

## Check the saved input

Run this Bash step from the tutorial module. Choose the saved regression
you want to protect. This example expects exactly one file.

```sh
set -euo pipefail
files=(testdata/fuzz/FuzzCache/fuzztape-*)
test "${#files[@]}" -eq 1
test -s "${files[0]}"
seed=${files[0]##*/}
go test -count=1 -json -run '^(TestCache|FuzzCache)$' -fuzztape.seed=1 |
  jq -es --arg seed "$seed" '
    [.[] | select(.Action == "pass") | .Test] |
    (index("TestCache/seed/" + $seed) != null) and
    (index("FuzzCache/" + $seed) != null)'
```

The step needs `jq`. It prints `true` when both subtests pass.
A missing file, a renamed target or a filter that selects no tests
should fail the job. For a larger corpus, set `seed` to the specific
filename and check that file directly.

## Search separately

Use a time budget for a longer search. Go can keep interesting inputs in
its local cache between runs.

```sh
go test -run '^$' -fuzz '^FuzzCache$' -fuzztime=10s
```

If a new failure appears, keep the input, fix the bug and check that the
saved case still reaches the intended operation. The
[candidate replay guide](replay.md) also checks the operation sequence.
