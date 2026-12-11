---
title: "Stateful fuzzing in plain go test"
description: "Drive your Go system with random operation sequences, shrink failures to minimal reproducers, and share one corpus between go test and go test -fuzz."
---

Drive your Go system with random operation sequences, shrink failures to minimal reproducers, and share one corpus between `go test` and `go test -fuzz`.

0 deps · Go 1.26+ · v0.4.0 · [GitHub](https://github.com/tmc/fuzztape) · [pkg.go.dev](https://pkg.go.dev/github.com/tmc/fuzztape) · [Agent Guide](docs/cheat-sheet.md)

```go
type cache struct { now int; sut, ref map[string]int; exp map[int][]string }
var cacheMachine = fuzztape.Machine[*cache]{
	Name: "FuzzCache",
	Init: func(*fuzztape.T) *cache {
		return &cache{sut: map[string]int{}, ref: map[string]int{}, exp: map[int][]string{}}
	},
	Ops: []fuzztape.Op[*cache]{
		{Name: "put", Apply: func(t *fuzztape.T, s *cache) {
			k, ttl := fuzztape.Pick(t.Tape, []string{"a", "b"}), fuzztape.IntRange(1, 4)(t.Tape)
			s.sut[k], s.ref[k] = s.now+ttl, s.now+ttl
			s.exp[s.now+ttl] = append(s.exp[s.now+ttl], k) // BUG: stale timer not canceled
		}},
		{Name: "tick", Apply: func(t *fuzztape.T, s *cache) {
			s.now++
			for _, k := range s.exp[s.now] { delete(s.sut, k) }
		}},
	},
	Check: func(t *fuzztape.T, s *cache) {
		for k, at := range s.ref {
			if at > s.now && s.sut[k] != at { t.Fatalf("key %q evicted early at t=%d", k, s.now) }
		}
	},
}
func FuzzCache(f *testing.F) { cacheMachine.Fuzz(f) }
func TestCache(t *testing.T) { cacheMachine.Run(t, 500) }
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
