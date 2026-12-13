---
title: "Cheat Sheet & Agent Guide"
description: Copyable fuzztape v0.6.0 model-based fuzzing skeleton, exact Go signatures, common failure modes, and deterministic verification loop.
---

Exact `github.com/tmc/fuzztape v0.6.0` contract for humans and coding agents. Every signature below matches `v0.6.0` (`Go 1.26+`, zero third-party dependencies).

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

## Exact `v0.6.0` Signature Quick-Reference

### Core Machine & Operations (`github.com/tmc/fuzztape`)

```go
type Machine[S any] struct {
	Init      func(t *T) S
	Ops       []Op[S]
	Check     func(t *T, s S) // must not draw from the tape
	MaxOps    int             // 0 means 64
	Name      string          // match "FuzzX" to share testdata/fuzz/FuzzX/; empty defaults to test name
	Bubble    bool            // run each case in a testing/synctest bubble
	Stall     time.Duration   // Bubble + Run wedge timeout; 0 means 30s, negative disables
	Health    Health          // zero value enables all health checks by default
	OnFailure func(t *testing.T, data []byte, r Result)
	OnExec    func(data []byte, r Result)
	Propose   func(in Input) [][]byte
}

func (m Machine[S]) Run(t *testing.T, iters int)
func (m Machine[S]) Fuzz(f *testing.F)
func (m Machine[S]) Exec(data []byte) Result
func (m Machine[S]) ExecTest(t *testing.T, data []byte) Result
func (m Machine[S]) Replay(t *testing.T, data []byte) bool
func (m Machine[S]) Shrink(data []byte, fails func(Result) bool) []byte
func (m Machine[S]) EncodeReplayToken(test string, data []byte) string

func Prop(t *testing.T, iters int, f func(*T))
func DecodeReplayToken(tok string) (test string, data []byte, err error)

type Health struct {
	MaxRejected    float64  // 0 means 0.5; negative disables
	MaxRejectedOps float64  // 0 means 0.9; negative disables
	MaxOverrun     float64  // 0 means 0.2; negative disables
	AllowUnapplied []string // []string{"*"} allows any op to go unapplied
	MinCases       int      // 0 means 20
}

type Input struct {
	Data  []byte
	Draws []Draw
	New   bool
}
func (in Input) Patch(i int, v uint64) ([]byte, bool)
func (in Input) PatchBytes(i int, b []byte) ([]byte, bool)

type Draw struct {
	Kind     string // "byte", "bool", "intN", "uint64", "bytes", or "advance"
	Bound    uint64
	Value    uint64
	Off, Len int
	Label    string
}

type Op[S any] struct {
	Name   string
	Weight int // 0 means 1; negative is a validation error
	When   func(s S) bool
	Apply  func(t *T, s S)
}

func NewOp[S, A any](name string, g Gen[A], apply func(t *T, s S, v A)) Op[S]
func NewRecordedOp[S, A any](name string, g Gen[A], render func(A) string, apply func(t *T, s S, v A)) Op[S]
func OpOver[S, E any](name string, candidates func(s S) []E, apply func(t *T, s S, e E)) Op[S]
func (op Op[S]) WithWeight(n int) Op[S]
```

`NewOp` does not record drawn arguments; use `NewRecordedOp` or `t.RecordArgs` for arguments in failure traces, and implement `String() string` on `S` so `Record.State` prints readable post-op states on reported failures.

### `T` and `Tape` (`github.com/tmc/fuzztape`)

`T` embeds `*Tape`, **not** `*testing.T`. It forwards reporting methods so ops cannot call `Run`, `Parallel`, or `Skip` inside a sequence or `synctest` bubble:

```go
type T struct {
	*Tape
}

func NewT(tb testing.TB, data []byte) *T
func (t *T) Fatalf(format string, args ...any)
func (t *T) Errorf(format string, args ...any)
func (t *T) Logf(format string, args ...any)
func (t *T) Rejectf(format string, args ...any)
func (t *T) RecordArgs(args string)
func (t *T) Target(score float64, label string)
func (t *T) Feature(kind string, key uint64)
func (t *T) Cleanup(f func())
func (t *T) TempDir() string
func (t *T) Helper()
func (t *T) Name() string

// Core Tape draws (available on t.Tape or directly via embedded *Tape):
func New(data []byte) *Tape
func (t *Tape) Bool() bool
func (t *Tape) Byte() byte
func (t *Tape) Bytes(max int) []byte
func (t *Tape) IntN(n int) int
func (t *Tape) Uint64() uint64
func (t *Tape) Span(name string, fn func())
func (t *Tape) Remaining() []byte
func (t *Tape) Advance(n int)
func (t *Tape) Pos() int
func (t *Tape) Len() int
func (t *Tape) Done() bool
```

Generic method spellings (`Tape.Draw`, `Tape.Pick`, `Tape.OneOf`, `Gen.Map`) are gated behind `//go:build go1.27` and are not available on Go 1.26; use `g(t.Tape)`, `fuzztape.Pick(t.Tape, opts)`, `fuzztape.OneOf(gens...)(t.Tape)`, and `fuzztape.Map(g, f)` for Go 1.26 compatibility.

### Generators (`github.com/tmc/fuzztape` & `regexgen`)

A `Gen[V]` is a function taking `*Tape` and returning `V`. Call constructors to obtain a `Gen[V]`, then invoke it with `(t.Tape)` (or pass it to `NewOp` / `model.Op`):

```go
type Gen[V any] func(*Tape) V

func Const[V any](v V) Gen[V]
func Map[A, B any](g Gen[A], f func(A) B) Gen[B]
func IntRange(lo, hi int) Gen[int]
func Int8() Gen[int8]   // also Int16, Int32, Int64
func Uint8() Gen[uint8] // also Uint16, Uint32, Uint64
func Float32() Gen[float32]
func Float64() Gen[float64]
func Float64Range(lo, hi float64) Gen[float64]
func Rune(tables ...*unicode.RangeTable) Gen[rune]
func Pick[V any](t interface{ IntN(n int) int }, opts []V) V
func OneOf[V any](gens ...Gen[V]) Gen[V]
func SliceOf[V any](g Gen[V], max int) Gen[[]V]
func Weighted[V any](opts []V, weights []int) Gen[V]
func Duration(lo, hi time.Duration) Gen[time.Duration]
func StringASCII(max int) Gen[string]
func StringUTF8(max int) Gen[string]

// github.com/tmc/fuzztape/regexgen
func Matching(pattern string) (fuzztape.Gen[string], error)
func MustMatching(pattern string) fuzztape.Gen[string]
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

| Trap | Wrong (breaks or starves) | Right (`v0.6.0`) |
| --- | --- | --- |
| **Generator receivers** | `t.IntRange(1, 5)` or `fuzztape.IntRange(t, 1, 5)` | `fuzztape.IntRange(1, 5)(t.Tape)` or `fuzztape.Pick(t.Tape, opts)` |
| **Corpus splitting** | Leaving `Machine.Name` empty alongside `FuzzX` (defaults to `testdata/fuzz/<test>/`, splitting it from `FuzzX`) | Set `Name: "FuzzX"` to match `func FuzzX(f *testing.F)` so `TestX` and `FuzzX` share `testdata/fuzz/FuzzX/` |
| **Dynamic preconditions** | Calling `t.Rejectf(...)` inside `Apply` when a collection is empty | Use `Op.When` for state guards or `fuzztape.OpOver` for rejection-free collection picks; verify op coverage with `stats.Report.Check` |
| **Health check failures** | Ignoring unapplied ops or >50% rejected / >20% overrun cases | Fix preconditions/draw sizes first; configure `Machine.Health` (e.g. `AllowUnapplied`) only when an op is genuinely rare |
| **Opaque failure traces** | Using `NewOp` on a state type without `String()` | Use `NewRecordedOp` or `t.RecordArgs` for arguments and implement `String() string` on `S` for readable `Record.State` |
| **Stale `ft1_` tokens** | Replaying a `ft1_` token after renaming, reordering, or reweighting ops | Verified `ft1_` tokens fail loudly on op-table drift; re-shrink or use `corpus.Audit` after schema edits |
| **Tautological models** | Mirroring SUT error/branch logic inside `Model` | Check an independent contract (conservation, prefix recovery, reference map) and prove it bites with a planted-bug canary |

## Deterministic Agent Verification Loop

Run these commands in order after authoring or editing a `fuzztape` harness:

```sh
go test -v -run '^TestX$' -fuzztape.seed=1 ./...      # deterministic replay & shrink (or -fuzztape.seed=name)
go run github.com/tmc/fuzztape/cmd/fuzztape@v0.6.0 test -run '^TestX$' ./... # guided Machine.Run (Go 1.26–1.27)
go test -run '^$' -fuzz '^FuzzX$' -fuzztime 10s ./... # bounded fuzzing
go test -race ./...                                   # verify saved corpus + canaries
```

1. **Deterministic seed run (`-fuzztape.seed=1` or `-fuzztape.seed=name`):** Reproduces failures reliably, prints the choice-shrunk op trace with post-op states and a verified `-fuzztape.replay=ft1_...` command, and saves shrunk seeds to `testdata/fuzz/FuzzX/`. Add `-fuzztape.failures=all` to collect distinct failure kinds or `-fuzztape.report=/abs/path.jsonl` for machine-readable verdicts.
2. **Guided `Machine.Run` (`fuzztape test`):** Compiles the current module with edge-coverage, comparison (REDQUEEN), and `internal/poll` syscall-fault overlays on Go 1.26–1.27.
3. **Bounded fuzzing (`-fuzz`):** Explores coverage-guided mutations against the shared corpus under `testdata/fuzz/FuzzX/`.
4. **Race & regression check (`-race`):** Replays every saved seed in `testdata/fuzz/FuzzX/` and validates canaries under the Go race detector.

To discover and fuzz every `Fuzz*` target across a module with per-target budgets:

```sh
go run github.com/tmc/fuzztape/cmd/fuzztape@v0.6.0 list
go run github.com/tmc/fuzztape/cmd/fuzztape@v0.6.0 run -time 60s
```
