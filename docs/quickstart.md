---
title: Write your first test
description: Find a stale timer with Fuzztape v0.4.0 and replay one saved input in a Go test and a fuzz target.
---

A cache gives a key one tick to live. Refresh it for two ticks.
One tick later, **the key should still be there**. We'll test that rule
without sleeping or relying on a wall clock.

## Set up a scratch module

Use Go 1.26.3 or later. This walkthrough uses the public v0.4.0 release.
You can start in any directory. All the code you need is on this page.

```sh
demo=$(mktemp -d)
cd "$demo"
export GOWORK=off
go mod init example.com/cache-demo
go get github.com/tmc/fuzztape@v0.4.0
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

Expect the test to fail. Look for these excerpts from a Go 1.26.3 run.

```text
key "a" evicted early at t=1
fuzztape: shrunk failing input to 48 bytes: 040000…
fuzztape: saved failing input to testdata/fuzz/FuzzCache/fuzztape-9c935f3aa425611
```

Each choice consumes bytes from the input, called a *tape*. Run just the
saved file against the faulty cache to see which calls survived shrinking.

```sh
go test -v -run '^FuzzCache$'
```

This also fails. The output includes the following sequence.

```text
fuzztape: op sequence (3 ops):
    put
    put
    tick
```

Both timers mention `a`. The second write extends its lifetime to tick 2.
At tick 1 the first timer blindly deletes the key,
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
=== RUN   TestCache/seed/fuzztape-9c935f3aa425611
=== RUN   FuzzCache/fuzztape-9c935f3aa425611
```

The seed number repeats a search. The file preserves one input.
Keep the file with the fix. To search beyond those 500 cases, run
`go test -run '^$' -fuzz '^FuzzCache$' -fuzztime 10s`.
Go keeps extra coverage inputs in its local fuzz cache. When you're done,
keep a copy of the module if you want to revisit it. Close this shell or
run `unset GOWORK` to restore normal workspace discovery.

Next, [keep this regression in CI](ci.md).

## Use the examples checkout

This optional section is for contributors with local copies of the
v0.6.0 candidate (`080e686`) and `fuzztape-examples` on `next-v060`.
These revisions may require repository access. The public exercise above
is complete. The candidate uses a different encoding and shrinks the same
scratch example to seven bytes. Keep the two versions' corpus files separate.

Set `core` to the absolute path of the candidate checkout.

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

With the candidate, [verify a replay token](replay.md) or [follow a write through a crash](field-guide/01-four-op-bug.md).
