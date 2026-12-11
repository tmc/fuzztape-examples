---
title: "Cheat Sheet & Agent Guide"
description: Copyable fuzztape v0.4.0 model-based fuzzing skeleton, exact Go signatures, common failure modes, and deterministic verification loop.
---

Exact `github.com/tmc/fuzztape v0.4.0` contract for humans and coding agents. Every signature below matches `v0.4.0` (`Go 1.26+`, zero third-party dependencies).

## Copyable Full-Contract Skeleton

Save as `example_test.go`. It compiles with zero external helpers, shares one corpus between `TestX` and `FuzzX`, compares `SUT` against an independent `Model`, and uses deterministic candidate iteration for `fuzztape.OpOver`:

```go
package example_test

import (
	"maps"
	"testing"

	"github.com/tmc/fuzztape"
	"github.com/tmc/fuzztape/model"
)

type (
	SUT   = map[string]int // replace with your system under test
	Model = map[string]int // replace with an independent reference model
	putIn struct {
		k string
		v int
	}
)

var (
	keys    = []string{"a", "b", "c"}
	machine = fuzztape.Machine[model.Pair[SUT, Model]]{
		Name: "FuzzX",
		Init: model.Init(
			func(*fuzztape.T) SUT { return SUT{} },
			func(*fuzztape.T) Model { return Model{} },
		),
		Ops: []fuzztape.Op[model.Pair[SUT, Model]]{
			model.Op("put",
				func(t *fuzztape.Tape) putIn { return putIn{fuzztape.Pick(t, keys), fuzztape.IntRange(1, 9)(t)} },
				func(_ *fuzztape.T, s SUT, a putIn) int { s[a.k] = a.v; return len(s) },
				func(_ *fuzztape.T, m Model, a putIn) int { m[a.k] = a.v; return len(m) },
			),
			fuzztape.OpOver("del",
				func(p model.Pair[SUT, Model]) []string {
					var live []string
					for _, k := range keys {
						if _, ok := p.Model[k]; ok {
							live = append(live, k)
						}
					}
					return live
				},
				func(_ *fuzztape.T, p model.Pair[SUT, Model], k string) { delete(p.SUT, k); delete(p.Model, k) },
			),
		},
		Check: func(t *fuzztape.T, p model.Pair[SUT, Model]) {
			if !maps.Equal(p.SUT, p.Model) {
				t.Fatalf("diverged: sut=%v model=%v", p.SUT, p.Model)
			}
		},
	}
)

func FuzzX(f *testing.F) { machine.Fuzz(f) }
func TestX(t *testing.T) { machine.Run(t, 500) }
```

## Exact `v0.4.0` Signature Quick-Reference

### Core Machine & Operations (`github.com/tmc/fuzztape`)

```go
type Machine[S any] struct {
	Init   func(t *T) S
	Ops    []Op[S]
	Check  func(t *T, s S) // must not draw from the tape
	MaxOps int             // 0 means 64
	Name   string          // match "FuzzX" to share testdata/fuzz/FuzzX/
	Bubble bool            // run each case in a testing/synctest bubble
	Stall  time.Duration   // Bubble + Run wedge timeout; 0 means 30s, negative disables
}

func (m Machine[S]) Run(t *testing.T, iters int)
func (m Machine[S]) Fuzz(f *testing.F)
func (m Machine[S]) Exec(data []byte) Result
func (m Machine[S]) Replay(t *testing.T, data []byte) bool

type Op[S any] struct {
	Name   string
	Weight int // 0 means 1
	When   func(s S) bool
	Apply  func(t *T, s S)
}

func NewOp[S, A any](name string, g Gen[A], apply func(t *T, s S, v A)) Op[S]
func NewRecordedOp[S, A any](name string, g Gen[A], render func(A) string, apply func(t *T, s S, v A)) Op[S]
func OpOver[S, E any](name string, candidates func(s S) []E, apply func(t *T, s S, e E)) Op[S]
func (op Op[S]) WithWeight(n int) Op[S]
```

### `T` and `Tape` (`github.com/tmc/fuzztape`)

`T` embeds `*Tape`, **not** `*testing.T`. It forwards reporting methods so ops cannot call `Run`, `Parallel`, or `Skip` inside a sequence or `synctest` bubble:

```go
type T struct {
	*Tape
}

func (t *T) Fatalf(format string, args ...any)
func (t *T) Errorf(format string, args ...any)
func (t *T) Logf(format string, args ...any)
func (t *T) Rejectf(format string, args ...any)
func (t *T) Cleanup(f func())
func (t *T) TempDir() string
func (t *T) Helper()
func (t *T) Name() string

// Core Tape draws (available on t.Tape or directly via embedded *Tape):
func (t *Tape) Bool() bool
func (t *Tape) Byte() byte
func (t *Tape) Bytes(max int) []byte
func (t *Tape) IntN(n int) int
func (t *Tape) Uint64() uint64
func (t *Tape) Draw[V any](g Gen[V]) V
func (t *Tape) Pick[V any](opts []V) V
func (t *Tape) OneOf[V any](gens ...Gen[V]) V
```

### Generators (`github.com/tmc/fuzztape`)

A `Gen[V]` is a function taking `*Tape` and returning `V`. Call constructors to obtain a `Gen[V]`, then invoke it with `(t.Tape)` (or pass it to `t.Draw(g)` or `model.Op`):

```go
type Gen[V any] func(*Tape) V

func IntRange(lo, hi int) Gen[int]
func Pick[V any](t interface{ IntN(n int) int }, opts []V) V
func OneOf[V any](gens ...Gen[V]) Gen[V]
func SliceOf[V any](g Gen[V], max int) Gen[[]V]
func Weighted[V any](opts []V, weights []int) Gen[V]
func Duration(lo, hi time.Duration) Gen[time.Duration]
func StringASCII(max int) Gen[string]
func StringUTF8(max int) Gen[string]
```

### Differential Models (`github.com/tmc/fuzztape/model`)

```go
type Pair[S, M any] struct {
	SUT   S
	Model M
}

func Init[S, M any](sut func(t *fuzztape.T) S, model func(t *fuzztape.T) M) func(t *fuzztape.T) Pair[S, M]
func Op[S, M, A any, R comparable](name string, g fuzztape.Gen[A], sut func(t *fuzztape.T, s S, v A) R, model func(t *fuzztape.T, m M, v A) R) fuzztape.Op[Pair[S, M]]
func OpFunc[S, M, A, R any](name string, g fuzztape.Gen[A], sut func(t *fuzztape.T, s S, v A) R, model func(t *fuzztape.T, m M, v A) R, equal func(got, want R) bool) fuzztape.Op[Pair[S, M]]
func Do[S, M, A any](name string, g fuzztape.Gen[A], sut func(t *fuzztape.T, s S, v A), model func(t *fuzztape.T, m M, v A)) fuzztape.Op[Pair[S, M]]
func Equal[S, M any, R comparable](sut func(s S) R, model func(m M) R) func(t *fuzztape.T, p Pair[S, M])
func EqualFunc[S, M, R any](sut func(s S) R, model func(m M) R, equal func(got, want R) bool) func(t *fuzztape.T, p Pair[S, M])
```

### Reproducers, Op Coverage, and Corpus Hygiene

```go
// github.com/tmc/fuzztape/repro
type Test struct {
	Package string
	Name    string
	Machine string
	Data    []byte
	Ops     []string
}
func Source(t Test) (string, error)
func File(t Test) (string, error)
func WriteFile(path string, t Test) error

// github.com/tmc/fuzztape/stats
func Wrap[S any](ops []fuzztape.Op[S]) ([]fuzztape.Op[S], *Report)
func (r *Report) Check(t interface {
	Logf(string, ...any)
	Errorf(string, ...any)
})
func (r *Report) Log(t interface{ Logf(string, ...any) })
func (r *Report) Missing() []string

// github.com/tmc/fuzztape/corpus
type Finding struct {
	Path   string
	Reason string
	Same   string
}
func Audit[S any](t *testing.T, m fuzztape.Machine[S], dir string) []Finding
```

## Wrong vs. Right (Common Agent Failure Modes)

| Trap | Wrong (breaks or starves) | Right (`v0.4.0`) |
| --- | --- | --- |
| **Generator receivers** | `t.IntRange(1, 5)` or `fuzztape.IntRange(t, 1, 5)` | `fuzztape.IntRange(1, 5)(t.Tape)` or `fuzztape.Pick(t.Tape, opts)` |
| **Corpus splitting** | Leaving `Machine.Name` empty alongside `FuzzX` | Set `Name: "FuzzX"` to match `func FuzzX(f *testing.F)` so `TestX` and `FuzzX` share `testdata/fuzz/FuzzX/` |
| **Dynamic preconditions** | Calling `t.Rejectf(...)` inside `Apply` when a collection is empty | Use `Op.When` for state guards or `fuzztape.OpOver` for rejection-free collection picks; verify op coverage with `stats.Report.Check` |
| **Tautological models** | Mirroring SUT error/branch logic inside `Model` | Check an independent contract (conservation, prefix recovery, reference map) and prove it bites with a planted-bug canary |

## Deterministic Agent Verification Loop

Run these three commands in order after authoring or editing a `fuzztape` harness:

```sh
go test -v -run '^TestX$' -fuzztape.seed=1 ./...      # deterministic replay & shrink
go test -run '^$' -fuzz '^FuzzX$' -fuzztime 10s ./... # bounded fuzzing
go test -race ./...                                   # verify saved corpus + canaries
```

1. **Deterministic seed run (`-fuzztape.seed=1`):** Reproduces failures reliably, prints the shrunk op trace, and saves shrunk seeds to `testdata/fuzz/FuzzX/`.
2. **Bounded fuzzing (`-fuzz`):** Explores coverage-guided mutations against the shared corpus under `testdata/fuzz/FuzzX/`.
3. **Race & regression check (`-race`):** Replays every saved seed in `testdata/fuzz/FuzzX/` and validates canaries under the Go race detector.

To discover and fuzz every `Fuzz*` target across a module with per-target budgets:

```sh
go run github.com/tmc/fuzztape/cmd/fuzztape@v0.4.0 list
go run github.com/tmc/fuzztape/cmd/fuzztape@v0.4.0 run -time 60s
```
