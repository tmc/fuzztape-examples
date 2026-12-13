---
title: Write your first test
description: Build a two-operation cache test, see the seven bytes that break it, and replay the regression after a fix.
---

A cache gives a key one tick to live. Refresh it for two ticks.
One tick later, **the key should still be there**. We'll test that rule
without sleeping or relying on a wall clock.

## Set up a scratch module

Use Go 1.26.3 or later. These pages target the v0.6.0 candidate at
[080e686](https://github.com/tmc/fuzztape/tree/080e686).
Start in a local checkout of `github.com/tmc/fuzztape` at that revision.
The replacement lets you try the candidate before a release tag exists.

```sh
core=$(pwd -P)
demo=$(mktemp -d)
cd "$demo"
go mod init example.com/cache-demo
go mod edit -replace="github.com/tmc/fuzztape=$core"
go get github.com/tmc/fuzztape
```

## Save the test

Create `cache_test.go`. Each case starts with empty maps. Two keys and
short lifetimes make repeated writes common. The timer deliberately
ignores refreshes.

```go
package cache_test

import (
	"testing"

	"github.com/tmc/fuzztape"
)

type state struct {
	now      int
	live     map[string]int
	want     map[string]int
	expireAt map[int][]string
}

var cacheMachine = fuzztape.Machine[*state]{
	Name: "FuzzCache",

	Init: func(*fuzztape.T) *state {
		return &state{
			live:     map[string]int{},
			want:     map[string]int{},
			expireAt: map[int][]string{},
		}
	},

	Ops: []fuzztape.Op[*state]{
		{Name: "put", Apply: func(t *fuzztape.T, s *state) {
			key := fuzztape.Pick(t.Tape, []string{"a", "b"})
			ttl := fuzztape.IntRange(1, 4)(t.Tape)
			exp := s.now + ttl

			s.live[key] = exp
			s.want[key] = exp

			s.expireAt[exp] = append(s.expireAt[exp], key)
		}},
		{Name: "tick", Apply: func(_ *fuzztape.T, s *state) {
			s.now++
			for _, key := range s.expireAt[s.now] {
				delete(s.live, key)
			}
		}},
	},

	Check: func(t *fuzztape.T, s *state) {
		for key, exp := range s.want {
			if exp > s.now && s.live[key] != exp {
				t.Fatalf("key %q evicted early at t=%d", key, s.now)
			}
		}
	},
}

func FuzzCache(f *testing.F) { cacheMachine.Fuzz(f) }
func TestCache(t *testing.T) { cacheMachine.Run(t, 500) }
```

## Read the failure

```sh
go test -v -run '^TestCache$' -fuzztape.seed=1
```

Expect a failing exit status. Here are the key lines with source locations omitted.

```text
key "a" evicted early at t=1
fuzztape: shrunk 4 ops -> 3 ops
fuzztape: shrunk failing input to 7 bytes: 00000000000101
```

Each choice consumes bytes from the input, called a *tape*. Read this
one left to right. The first byte of each group picks an operation.

```text
00 00 00   put   key a   lifetime 1
00 00 01   put   key a   lifetime 2
01         tick
```

Both timers mention `a`. The first timer blindly deletes the key,
even though `want["a"]` now says 2. The model remembers only the latest
deadline, so it can catch a mistake in the timer queue.

## Fix the timer and replay

Replace `delete(s.live, key)` inside the loop with this guard.

```go
if s.live[key] == s.now {
	delete(s.live, key)
}
```

Leave the file under `testdata/fuzz/FuzzCache/` in place. Run both tests.

```sh
go test -v -run '^(TestCache|FuzzCache)$' -fuzztape.seed=1
```

Look for the same filename twice, then `PASS`.

```text
=== RUN   TestCache/seed/fuzztape-d4ce9aa2142381c
=== RUN   FuzzCache/fuzztape-d4ce9aa2142381c
```

The seed number repeats a search. The file preserves one input.
Keep the file with the fix. To search beyond those 500 cases, run
`go test -run '^$' -fuzz '^FuzzCache$' -fuzztime 10s`.
Go keeps extra coverage inputs in its local fuzz cache.

## Use the examples checkout

To try the examples directly, use Go 1.26.3 or later and local checkouts of
[Fuzztape at 080e686](https://github.com/tmc/fuzztape/tree/080e686) and
`fuzztape-examples` on `next-v060`. Set `core` to the absolute path of
the first checkout if you skipped the scratch module above.

From the examples root, override the machine-specific path in a temporary
copy of `go.mod`. This command runs the [homepage demo](../README.md).

```sh
moddir=$(mktemp -d)
cp go.mod "$moddir/examples.mod"
go mod edit -modfile="$moddir/examples.mod" \
  -replace="github.com/tmc/fuzztape=$core"
go test -modfile="$moddir/examples.mod" -count=1 -v ./ttlcache \
  -run '^(TestShrinkRefresh|TestCache|FuzzCache)$' -fuzztape.seed=1
```

Add the same `-modfile` flag to root commands if you need this override.
Nested modules use their own `go.mod`. The [full cache](../ttlcache/README.md)
also draws values and variable time steps, so its tapes have a different format.

Next, [verify a replay in CI](replay.md) or [follow a write through a crash](field-guide/01-four-op-bug.md).
