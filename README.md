---
title: "Stateful fuzzing in plain go test"
description: "Drive your Go system with random operation sequences, shrink failures to minimal reproducers, and share one corpus between go test and go test -fuzz."
---

Drive your Go system with random operation sequences, shrink failures to minimal reproducers, and share one corpus between `go test` and `go test -fuzz`.

0 deps · Go 1.26+ · v0.4.0 · [GitHub](https://github.com/tmc/fuzztape) · [pkg.go.dev](https://pkg.go.dev/github.com/tmc/fuzztape) · [Agent Guide](docs/cheat-sheet.md)

Suppose a TTL cache schedules each key's expiration on a future tick, and forgets to cancel the old timer when a key is overwritten:

```go
type state struct {
	now      int
	live     map[string]int   // cache under test: key -> expiry tick
	want     map[string]int   // reference model: key -> latest expiry tick
	expireAt map[int][]string // scheduled expirations per tick
}

var cacheMachine = fuzztape.Machine[*state]{
	Name: "FuzzCache", // shares testdata/fuzz/FuzzCache/ between Test and Fuzz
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
			s.expireAt[exp] = append(s.expireAt[exp], key) // BUG: old timer still queued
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

func FuzzCache(f *testing.F) { cacheMachine.Fuzz(f) }     // coverage-guided fuzzing
func TestCache(t *testing.T) { cacheMachine.Run(t, 500) } // replay seeds + 500 cases
```

`go test` collapses random bytes into a 3-op minimal reproducer and saves it to `testdata/fuzz/FuzzCache/`:

```text
fuzztape: shrunk failing input to 7 bytes: 00000000000101
fuzztape: saved failing input to testdata/fuzz/FuzzCache/fuzztape-d4ce9aa2142381c
fuzztape: draws (3 ops, 7 choices, 7 bytes):
    op 0 put   ("a", ttl=1)
    op 1 put   ("a", ttl=2)
    op 2 tick  (t=1)
    failure: check: key "a" evicted early at t=1
```

Overwriting `"a"` at `t=0` with `ttl=2` left the `ttl=1` timer queued, so `tick` at `t=1` evicted the refreshed key.

**[Follow the 5-minute Quickstart →](docs/quickstart.md)**

## Try it and climb the 3-rung progression

```sh
go get github.com/tmc/fuzztape@v0.4.0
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

## Where to go next

- **[Quickstart](docs/quickstart.md)** — Run, fix, and upgrade the TTL cache hero to `model.Pair` + `OpOver`.
- **[Field Guide](docs/field-guide/01-four-op-bug.md)** — Sequence bugs, non-tautological models, negative-control canaries, concurrency (`sched`/`linear`), and C/Swift harnesses.
- **[API Reference](docs/api-reference.md)** — Package-by-package catalog of `fuzztape v0.4.0`.
- **[API Cheat Sheet & Agent Guide](docs/cheat-sheet.md)** — Exact `v0.4.0` signatures, copyable `model.Pair` + `OpOver` skeleton, and Wrong-vs-Right traps.
- **[Compare & FAQ](docs/compare.md)** — Zero lock-in (`repro.WriteFile`) and architectural comparison with `go test -fuzz`, `rapid`, and `hegel-go`.
