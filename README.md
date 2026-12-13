---
title: "Stateful fuzzing in plain go test"
description: "Drive your Go system with random operation sequences, shrink failures to small reproducers, and share one corpus between go test and go test -fuzz."
---

![Fuzztape](docs/assets/brand/signature-cobalt.svg)

Drive your Go system with random operation sequences, shrink failures to small reproducers, and share one corpus between `go test` and `go test -fuzz`.

0 deps · Go 1.26+ · v0.6.0 · [GitHub](https://github.com/tmc/fuzztape) · [pkg.go.dev](https://pkg.go.dev/github.com/tmc/fuzztape) · [Agent Guide](docs/cheat-sheet.md)

**[Replay & JSON Verdicts](docs/replay.md)** — Shrink a saved failure with `Machine.Shrink`, replay its verified `ft1_` token against a fix, and read the `-fuzztape.report` JSONL verdict.

Suppose a TTL cache schedules each key's expiration on a future tick, and forgets to cancel the old timer when a key is overwritten:

```go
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

The [quickstart](docs/quickstart.md) reproduces the bug with seed 1.
Here is the sequence that matters, with the logical clock shown explicitly.

| Time | Operation | What happens |
| --- | --- | --- |
| 0 | `put("a", 1)` | Queue an expiration at tick 1. |
| 0 | `put("a", 2)` | Move the deadline to tick 2. |
| 1 | `tick()` | The old timer deletes the new entry a tick early. |

The fix is to check the current deadline before deleting the entry.

**[Follow the 5-minute Quickstart →](docs/quickstart.md)**

## Run the examples

From the root of this checkout, run the saved regression first, then the Go suite.

```sh
go test -count=1 -v ./ttlcache -run '^TestCacheRefreshReplay$'
go test -race ./...
```

<CardGroup cols={3}>
<Card title="1. framedstream" href="framedstream/README.md">
Typed `Gen` draws and partial I/O fault injection verifying exact byte conservation on retry.
</Card>
<Card title="2. transferledger" href="transferledger/README.md">
Differential models with `model.Pair`, preconditions (`When` vs. `OpOver` vs. `T.Rejectf`), and conservation invariants.
</Card>
<Card title="3. walstore" href="walstore/README.md">
Crash-recovery WAL with a prefix oracle, TLA+ spec checking, allocation budgets, `repro` regression generation, and the `introduce -> reproduce -> fix` git history.
</Card>
</CardGroup>

## More examples

- **[httpapi](httpapi/README.md)** — Bearer-authenticated HTTP notes service driven over `httptest.Server`, with a canary for a missing `DELETE` ownership check.
- **[leasepool](leasepool/README.md)** — Sequential resource pool checked for leaks with `budget.Ledger`.
- **[ttlcache](ttlcache/README.md)** — Logical-clock TTL cache with a stale-expiry canary.
- **[boundedrecord](boundedrecord/README.md)** — Length-prefixed record decoder bounded with `budget.Alloc`.
- **[workqueue](workqueue/README.md)**, **[walreset](walreset/README.md)**, **[cachedstore](cachedstore/README.md)** — Concurrency harnesses using `sched` and `linear`.

## Where to go next

- **[Quickstart](docs/quickstart.md)** — Run, fix, and upgrade the TTL cache hero to `model.Pair` + `OpOver`.
- **[Field Guide](docs/field-guide/01-four-op-bug.md)** — Sequence bugs, non-tautological models, negative-control canaries, concurrency (`sched`/`linear`), and C/Swift harnesses.
- **[API Reference](docs/api-reference.md)** — Package-by-package catalog of `fuzztape v0.6.0`.
- **[API Cheat Sheet & Agent Guide](docs/cheat-sheet.md)** — Exact `v0.6.0` signatures, copyable `model.Pair` + `OpOver` skeleton, and Wrong-vs-Right traps.
- **[Compare & FAQ](docs/compare.md)** — Zero lock-in (`repro.WriteFile`) and architectural comparison with `go test -fuzz`, `rapid`, and `hegel-go`.
