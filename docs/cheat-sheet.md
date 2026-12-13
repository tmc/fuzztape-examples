---
title: Agent cheat sheet
description: Copy a model-based test, keep candidate order deterministic, and verify what a passing result covers.
---

**Before editing**, identify the module with `go env GOMOD` and the
dependency with `go list -m github.com/tmc/fuzztape`. Check for a local
replacement. The [API reference](api-reference.md) describes the v0.6.0 candidate.

## Start with a check you can falsify

Use the [v0.4.0 setup](quickstart.md#set-up-a-scratch-module) in a new
directory. Save this as `set_test.go`. Keep it separate from the cache
example because the two files use different package names.
A map stores a set. A bit mask independently records which values should
exist. Deletion candidates come from the mask in ascending order.

```go
package set_test

import (
	"testing"

	"github.com/tmc/fuzztape"
	"github.com/tmc/fuzztape/model"
)

type set = map[int]bool
type pair = model.Pair[set, *uint]

var machine = fuzztape.Machine[pair]{
	Name: "FuzzSet",
	Init: model.Init(
		func(*fuzztape.T) set { return set{} },
		func(*fuzztape.T) *uint { return new(uint) },
	),
	Ops: []fuzztape.Op[pair]{
		model.Do("add", fuzztape.IntRange(0, 7),
			func(_ *fuzztape.T, s set, i int) { s[i] = true },
			func(_ *fuzztape.T, m *uint, i int) { *m |= 1 << i },
		),
		fuzztape.OpOver("remove", func(p pair) []int {
			var live []int
			for i := range 8 {
				if *p.Model&(1<<i) != 0 {
					live = append(live, i)
				}
			}
			return live
		}, func(_ *fuzztape.T, p pair, i int) {
			delete(p.SUT, i)
			*p.Model &^= 1 << i
		}),
	},
	Check: func(t *fuzztape.T, p pair) {
		for i := range 8 {
			if p.SUT[i] != (*p.Model&(1<<i) != 0) {
				t.Fatalf("membership differs for %d", i)
			}
		}
	},
}

func TestSet(t *testing.T) { machine.Run(t, 500) }
func FuzzSet(f *testing.F) { machine.Fuzz(f) }
```

```sh
go test -count=1 -run '^TestSet$' -fuzztape.seed=1
```

To test the check, temporarily omit `delete(p.SUT, i)` in the scratch
copy. The first successful removal should leave a stale member. Restore
the line and rerun with the saved corpus.

## Review a harness

Check the version first. The replay tokens and JSONL reports below
require the v0.6.0 candidate. With v0.4.0, check the saved filename in
both test runs as in the [cache walkthrough](quickstart.md#fix-the-timer-and-replay).

| Symptom | Check first |
| --- | --- |
| No useful operations | Use `When` for state guards, `OpOver` for a live collection, `Rejectf` for a constraint known only after drawing. |
| Same bytes, different calls | Sort candidates, reset state in `Init`, draw time and faults from the tape. |
| Both sides agree on a wrong answer | Draw once. Give the model a different representation. [Plant a fault](field-guide/03-negative-controls.md). |
| Trace lacks arguments | Use `NewRecordedOp` or `T.RecordArgs`. |
| Bubble fails in `Exec` | Use `ExecTest` and inspect the result. |
| Green CI, no replay | Require a matching token and [JSONL verdict](replay.md). |

Record the exact command, module revision, seed or token, and any skips.
A bounded run says which cases ran. It cannot rule out every other sequence.
