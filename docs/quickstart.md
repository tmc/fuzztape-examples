---
title: Quickstart
description: Run, fix, and fuzz the TTL cache hero from the home page, upgrade it to model.Pair and OpOver, and climb the three-rung stateful fuzzing ladder.
---

This guide continues directly from the TTL cache machine on the home page. In five minutes you will catch and fix the stale-timer bug, fuzz against the shared corpus, split the system under test from its reference model, and run the multi-target CLI.

## Prerequisites & install

- **Go 1.26+** (`testing/synctest` bubbles and deterministic scheduler support rely on Go 1.26 standard library APIs).
- **Zero third-party dependencies:** `github.com/tmc/fuzztape` depends only on the Go standard library.

Start in a new directory so the failing example saves its input outside your project.

```sh
mkdir cache-demo
cd cache-demo
go mod init example.com/cache-demo
go get github.com/tmc/fuzztape@v0.6.0
```

## Step 1 — Paste & run the TTL cache hero

Save this self-contained test as `cache_test.go`. It models a TTL cache backed by a timing wheel (`expireAt map[int][]string`) with a classic bug: overwriting key `"a"` with a longer TTL leaves the earlier expiry queued, which later evicts the refreshed key.

```go
package cache_test

import (
	"testing"

	"github.com/tmc/fuzztape"
)

// state holds the cache under test alongside a tiny reference model.
type state struct {
	now      int              // logical clock, advanced by tick
	live     map[string]int   // cache under test: key -> expiry tick
	want     map[string]int   // reference model: key -> latest expiry tick
	expireAt map[int][]string // timing wheel: tick -> keys scheduled to expire
}

// A Machine turns a flat []byte input ("choice tape") into a sequence of
// typed operations, shrinking any failing sequence automatically.
var cacheMachine = fuzztape.Machine[*state]{
	Name: "FuzzCache", // shares testdata/fuzz/FuzzCache/ between Test and Fuzz

	// Init creates a fresh system and reference model for each fuzz case.
	Init: func(*fuzztape.T) *state {
		return &state{
			live:     map[string]int{},
			want:     map[string]int{},
			expireAt: map[int][]string{},
		}
	},

	// Ops are selected and parameterized from t.Tape until the tape runs out.
	Ops: []fuzztape.Op[*state]{
		{Name: "put", Apply: func(t *fuzztape.T, s *state) {
			// Draw a small key space and short TTL so collisions happen quickly.
			key := fuzztape.Pick(t.Tape, []string{"a", "b"})
			ttl := fuzztape.IntRange(1, 4)(t.Tape)
			exp := s.now + ttl

			s.live[key] = exp // update cache under test
			s.want[key] = exp // record expected expiry in reference model
			// BUG: overwriting a key leaves its earlier timer entry queued.
			s.expireAt[exp] = append(s.expireAt[exp], key)
		}},
		{Name: "tick", Apply: func(_ *fuzztape.T, s *state) {
			// Advance the clock and evict every key scheduled for this tick.
			s.now++
			for _, key := range s.expireAt[s.now] {
				delete(s.live, key)
			}
		}},
	},

	// Check runs after every op: any key whose latest expiry is in the future
	// must still be present in the cache with that expiry.
	Check: func(t *fuzztape.T, s *state) {
		for key, exp := range s.want {
			if exp > s.now && s.live[key] != exp {
				t.Fatalf("key %q evicted early at t=%d", key, s.now)
			}
		}
	},
}

// FuzzCache uses Go's coverage-guided fuzzer; TestCache replays saved seeds
// from testdata/fuzz/FuzzCache/ and runs 500 fresh cases under plain `go test`.
func FuzzCache(f *testing.F) { cacheMachine.Fuzz(f) }
func TestCache(t *testing.T) { cacheMachine.Run(t, 500) }
```

Run it with a fixed seed:

```sh
go test -v -run '^TestCache$' -fuzztape.seed=1
```

Expect this test to fail. With `v0.6.0` and seed 1, the first case
evicts a refreshed key and choice-level shrinking reduces it to 3 ops
(7 bytes). These lines are from that run, with file names and the
choice breakdown omitted.

```text
=== RUN   TestCache/case0000
key "a" evicted early at t=1
fuzztape: shrunk 4 ops -> 3 ops
fuzztape: op sequence (3 ops):
	0: put => &{0 map[a:1] map[a:1] map[1:[a]]}
	1: put => &{0 map[a:2] map[a:2] map[1:[a] 2:[a]]}
	2: tick => &{1 map[] map[a:2] map[1:[a] 2:[a]]}
fuzztape: replay: go test example.com/cache-demo -run '^TestCache$' -fuzztape.replay=ft1_...
fuzztape: shrunk failing input to 7 bytes: 00000000000101
fuzztape: saved failing input to testdata/fuzz/FuzzCache/fuzztape-d4ce9aa2142381c
```

The seed chooses a search. The file preserves one failing input.
Keep the file while changing the code so the next run checks the same case.

Now apply the one-line fix in `tick` so stale timer entries only delete keys whose current expiry has actually arrived:

```go
for _, key := range s.expireAt[s.now] {
	if s.live[key] <= s.now {
		delete(s.live, key)
	}
}
```

Re-run the same command:

```sh
go test -v -run '^TestCache$' -fuzztape.seed=1
```

Look for `TestCache/seed/fuzztape-d4ce9aa2142381c` before the first
random case. The saved case and all 500 fresh cases should now pass.

Commit `testdata/fuzz/FuzzCache/` with your fix so the bug stays a permanent regression test.

## Step 2 — Fuzz with the shared corpus

Hand the same machine to Go's coverage-guided fuzzer:

```sh
go test -run '^$' -fuzz '^FuzzCache$' -fuzztime 10s
```

Setting `Name: "FuzzCache"` on `cacheMachine` matches the function name `func FuzzCache(f *testing.F)`. That links both entry points to one corpus directory (`testdata/fuzz/FuzzCache/`):

- Failures shrunk by `go test` (`TestCache`) are saved to `testdata/fuzz/FuzzCache/` and immediately seed `go test -fuzz`.
- Failing inputs saved by `go test -fuzz` become regression tests when you commit them. Coverage-increasing inputs kept only in the Go fuzz cache do not travel with your checkout.

Leaving `Machine.Name` empty defaults to the test name (`testdata/fuzz/TestCache/`), which would split the corpus from `FuzzCache`. Set `Name: "FuzzCache"` explicitly so `TestCache` and `FuzzCache` share one corpus directory.

## Step 3 — Upgrade to `model.Pair` and `OpOver`

In `cache_test.go`, the cache (`live`, `expireAt`) and reference map (`want`) share one struct. Save the next example as `pair_test.go` alongside it. For real packages, separate them with `github.com/tmc/fuzztape/model`:

- `model.Pair[S, M]` holds `.SUT` and `.Model` side by side.
- `model.Init(newSUT, newModel)` constructs both per case.
- `model.Op` draws one argument from the tape, passes it to both sides, and fails automatically if their return values differ. (`model.Do` does the same for void operations.)
- `fuzztape.OpOver` picks one element from a live candidate slice and disables the op automatically when the slice is empty.

Here is the TTL cache upgraded with `model.Pair`, a return-checking `get` op via `model.Op`, and a `delete` op over live keys via `fuzztape.OpOver`:

```go
package cache_test

import (
	"slices"
	"testing"

	"github.com/tmc/fuzztape"
	"github.com/tmc/fuzztape/model"
)

type ttlCache struct {
	now int
	val map[string]int
	exp map[int][]string
}

func newTTLCache(*fuzztape.T) *ttlCache {
	return &ttlCache{val: map[string]int{}, exp: map[int][]string{}}
}

func (c *ttlCache) Put(k string, ttl int) {
	c.val[k] = c.now + ttl
	c.exp[c.now+ttl] = append(c.exp[c.now+ttl], k)
}

func (c *ttlCache) Get(k string) bool { return c.val[k] > c.now }
func (c *ttlCache) Delete(k string)   { delete(c.val, k) }

func (c *ttlCache) Tick() {
	c.now++
	for _, k := range c.exp[c.now] {
		if c.val[k] <= c.now {
			delete(c.val, k)
		}
	}
}

type refCache struct {
	now int
	val map[string]int
}

func newRefCache(*fuzztape.T) *refCache   { return &refCache{val: map[string]int{}} }
func (r *refCache) Put(k string, ttl int) { r.val[k] = r.now + ttl }
func (r *refCache) Get(k string) bool     { return r.val[k] > r.now }
func (r *refCache) Delete(k string)       { delete(r.val, k) }
func (r *refCache) Tick()                 { r.now++ }

func (r *refCache) liveKeys() []string {
	var keys []string
	for k, at := range r.val {
		if at > r.now {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys) // deterministic order for stable tape replay
	return keys
}

type cacheState = model.Pair[*ttlCache, *refCache]

type putArg struct {
	key string
	ttl int
}

var (
	keyGen = func(t *fuzztape.Tape) string { return fuzztape.Pick(t, []string{"a", "b"}) }
	putGen = func(t *fuzztape.Tape) putArg {
		return putArg{key: keyGen(t), ttl: fuzztape.IntRange(1, 4)(t)}
	}
	nopGen = func(*fuzztape.Tape) struct{} { return struct{}{} }
)

var pairedCacheMachine = fuzztape.Machine[cacheState]{
	Name: "FuzzPairedCache",
	Init: model.Init(newTTLCache, newRefCache),
	Ops: []fuzztape.Op[cacheState]{
		model.Do("put", putGen,
			func(_ *fuzztape.T, s *ttlCache, a putArg) { s.Put(a.key, a.ttl) },
			func(_ *fuzztape.T, m *refCache, a putArg) { m.Put(a.key, a.ttl) },
		),
		model.Op("get", keyGen,
			func(_ *fuzztape.T, s *ttlCache, k string) bool { return s.Get(k) },
			func(_ *fuzztape.T, m *refCache, k string) bool { return m.Get(k) },
		),
		model.Do("tick", nopGen,
			func(_ *fuzztape.T, s *ttlCache, _ struct{}) { s.Tick() },
			func(_ *fuzztape.T, m *refCache, _ struct{}) { m.Tick() },
		),
		fuzztape.OpOver("delete",
			func(p cacheState) []string { return p.Model.liveKeys() },
			func(_ *fuzztape.T, p cacheState, k string) {
				p.SUT.Delete(k)
				p.Model.Delete(k)
			},
		),
	},
	Check: func(t *fuzztape.T, p cacheState) {
		for k := range p.Model.val {
			if p.SUT.Get(k) != p.Model.Get(k) {
				t.Fatalf("key %q diverged at t=%d", k, p.Model.now)
			}
		}
	},
}

func FuzzPairedCache(f *testing.F) { pairedCacheMachine.Fuzz(f) }
func TestPairedCache(t *testing.T) { pairedCacheMachine.Run(t, 500) }
```

Run the paired test before starting a fuzz campaign.

```sh
go test -run '^TestPairedCache$' -fuzztape.seed=1
```

Choosing the right precondition mechanism keeps the fuzzer from wasting tape bytes on invalid draws:

| Mechanism | When to use it | Tape cost when inapplicable |
| --- | --- | --- |
| `fuzztape.OpOver` | Selecting one item from a dynamic collection (live keys, open handles). Automatically disabled when empty. | Zero — not eligible while empty |
| `Op.When` | Boolean state guard that can be checked before drawing parameters (e.g., `len(s.accounts) >= 2`). | Zero — filtered out before selection |
| `t.Rejectf` | Last resort when applicability depends on the drawn parameter itself (e.g., `from == to`). | Consumes tape bytes and discards the op |

## Step 4 — Zero-import multi-target CLI

Standard `go test -fuzz` runs only one target in one package per invocation. The `fuzztape` CLI discovers every `Fuzz*` target in your module — even before you add `fuzztape` to `go.mod` — and runs them sequentially with a separate time budget for each target. With two targets, the second command budgets about two minutes plus build time.

```sh
go run github.com/tmc/fuzztape/cmd/fuzztape@v0.6.0 list
go run github.com/tmc/fuzztape/cmd/fuzztape@v0.6.0 run -time 60s
```

To run `Machine.Run` with edge-coverage and comparison guidance under `go test` (Go 1.26–1.27), use `fuzztape test`:

```sh
go run github.com/tmc/fuzztape/cmd/fuzztape@v0.6.0 test ./...
```

## Step 5 — Climb the 3-rung walkthrough

This repository organizes three progressively deeper examples. Climb them in order — each rung adds one new technique on top of what you just built:

1. **Rung 1 — Typed generators & I/O faults:** [framedstream](../framedstream/README.md) ([machine_test.go](https://github.com/tmc/fuzztape-examples/blob/main/framedstream/machine_test.go)) wraps an `io.ReadWriter` in `faults.ReadWriter` to inject short writes and read errors while recording readable labels with `NewRecordedOp`.
2. **Rung 2 — Differential models & preconditions:** [transferledger](../transferledger/README.md) ([machine_test.go](https://github.com/tmc/fuzztape-examples/blob/main/transferledger/machine_test.go)) pairs a ledger with a reference model via `model.Pair`, enforces total-supply conservation, and demonstrates `T.Rejectf` for self-transfers.
3. **Rung 3 — Crash-recovery system & zero lock-in:** [walstore](../walstore/README.md) ([machine_test.go](https://github.com/tmc/fuzztape-examples/blob/main/walstore/machine_test.go)) combines a crash-prefix oracle, `fuzztape.OpOver`, `Bubble: true` (`testing/synctest`), a TLA+ spec ([WAL.tla](https://github.com/tmc/fuzztape-examples/blob/main/walstore/testdata/WAL.tla)), and `repro.WriteFile` regression generation.

## Where to go next

- [Replay & JSON Verdicts](replay.md) — Shrink a saved TTL regression, replay its verified `ft1_` token, and inspect the JSONL verdict.
- [Field Guide 01: The 4-Op Bug](field-guide/01-four-op-bug.md) — why single-state unit tests miss multi-step sequences.
- [API Cheat Sheet & Agent Guide](cheat-sheet.md) — exact `v0.6.0` signatures, copyable `model.Pair` + `OpOver` skeleton, and common traps.
- [API Reference & Capability Tour](api-reference.md) — every package in `fuzztape v0.6.0`.
- [Compare & FAQ](compare.md) — zero lock-in and how `fuzztape` compares with `rapid` and `testing/quick`.
