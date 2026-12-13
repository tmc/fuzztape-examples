---
title: API reference
description: Choose an execution method, decode a tape, check outcomes, and look up the candidate's package and command interfaces.
---

Use `Machine.Run` for a stateful test, `Machine.Fuzz` for a Go fuzz
target, and `Prop` for a single property. See the [working test](quickstart.md)
or [copy a paired model](cheat-sheet.md).

This reference uses Go 1.26.3 and the [v0.6.0 candidate](https://github.com/tmc/fuzztape/tree/080e686).
For all exported declarations in the version your module actually builds, run
`go doc -all github.com/tmc/fuzztape`. Append a package path such as `/model`
to inspect a subpackage.

## Execution

```go
func DecodeReplayToken(tok string) (test string, data []byte, err error)
func Prop(t *testing.T, iters int, f func(*T))
func (m Machine[S]) EncodeReplayToken(test string, data []byte) string
func (m Machine[S]) Exec(data []byte) Result
func (m Machine[S]) ExecTest(t *testing.T, data []byte) Result
func (m Machine[S]) Fuzz(f *testing.F)
func (m Machine[S]) Replay(t *testing.T, data []byte) bool
func (m Machine[S]) Run(t *testing.T, iters int)
func (m Machine[S]) Shrink(data []byte, fails func(Result) bool) []byte
func (m Machine[S]) Splits(t *testing.T, data []byte) []int
func (m Machine[S]) Trace(t *testing.T, data []byte) []string
```

| Method | Result and boundary |
| --- | --- |
| `Run` | Replays saved seeds before random cases. Can shrink and save failures. `Health` checks the random cases. |
| `Fuzz` | Registers a byte target with Go. Go controls the fuzz workers and minimization. |
| `Replay` | Reports through a `replay` subtest and returns its success. |
| `Exec` | Returns a `Result` with records and the first failure. A machine with `Bubble` set needs an existing bubble. |
| `ExecTest` | Returns a result and supplies the bubble when required. Inspect `Result.Failure` yourself. |
| `Shrink` | Tries smaller tapes against the predicate. With `nil`, matches the original failure. No confirmation runs or deadline. For a bubble machine, call inside a bubble. |
| `Trace` and `Splits` | Decode names with rejection markers or operation offsets for [splicing](../walstore/README.md). |
| `EncodeReplayToken` | Names the destination test. Decoding alone does not verify that the machine followed the same path. [Verify a replay](replay.md). |

## Operations

```go
func NewOp[S, A any](name string, g Gen[A], apply func(t *T, s S, v A)) Op[S]
func NewRecordedOp[S, A any](name string, g Gen[A], render func(A) string, apply func(t *T, s S, v A)) Op[S]
func OpOver[S, E any](name string, candidates func(s S) []E, apply func(t *T, s S, e E)) Op[S]
func (op Op[S]) WithWeight(n int) Op[S]
```

The `Machine.Init` function constructs fresh state. `Op.When` filters before selection.
A zero weight counts as one. Negative weights are invalid. `OpOver` selects
from the current candidates and disables the operation when there are none.
Keep their order stable. `NewRecordedOp` adds rendered arguments to a
trace. In a hand-written operation use `T.RecordArgs`.

Report a violation with `T.Fatalf` or `T.Errorf`. Use `T.Rejectf` only
for an inapplicable operation. It cannot undo a mutation. `Machine.Check`
checks state after an applied operation and must not draw. A zero `MaxOps`
sets a ceiling of 64 operations. An input may end earlier.

## Values and tapes

A `Gen[V]` is a function from `*Tape` to `V`. For example,
`fuzztape.IntRange(1, 4)(t.Tape)` chooses a lifetime from 1 through 4.

```go
func Pick[V any](t interface{ IntN(n int) int }, opts []V) V
func Const[V any](v V) Gen[V]
func Duration(lo, hi time.Duration) Gen[time.Duration]
func Float32() Gen[float32]
func Float64() Gen[float64]
func Float64Range(lo, hi float64) Gen[float64]
func Int16() Gen[int16]
func Int32() Gen[int32]
func Int64() Gen[int64]
func Int8() Gen[int8]
func IntRange(lo, hi int) Gen[int]
func Map[A, B any](g Gen[A], f func(A) B) Gen[B]
func OneOf[V any](gens ...Gen[V]) Gen[V]
func Rune(tables ...*unicode.RangeTable) Gen[rune]
func SliceOf[V any](g Gen[V], max int) Gen[[]V]
func StringASCII(max int) Gen[string]
func StringUTF8(max int) Gen[string]
func Uint16() Gen[uint16]
func Uint32() Gen[uint32]
func Uint64() Gen[uint64]
func Uint8() Gen[uint8]
func Weighted[V any](opts []V, weights []int) Gen[V]
func (g Gen[V]) Or(alts ...Gen[V]) Gen[V]
```

Use `Map` to transform a draw and `SliceOf` to bound a collection.
`Pick` draws immediately. `Weighted` builds a reusable generator.
`Tape.Span` groups related reads for shrinking. Use `Remaining` and
`Advance` together when a separate decoder reports how much it consumed.

```go
func New(data []byte) *Tape
func (t *Tape) Advance(n int)
func (t *Tape) Bool() bool
func (t *Tape) Byte() byte
func (t *Tape) Bytes(max int) []byte
func (t *Tape) Done() bool
func (t *Tape) IntN(n int) int
func (t *Tape) Len() int
func (t *Tape) Pos() int
func (t *Tape) Remaining() []byte
func (t *Tape) Span(name string, fn func())
func (t *Tape) Uint64() uint64
```

## Reports and search

The zero value of `Health` is active. Rejected cases applied nothing.
An overrun means initialization or the first operation exhausted the input
before a complete first operation could be decoded. Check the counts before
adjusting thresholds. [Measure individual operations](field-guide/03-negative-controls.md)
when a rare path matters.

The `Machine.Propose` hook offers new inputs during search. Use `Input.Patch` or
`PatchBytes` to edit draws. Keep decoding independent of the proposal
strategy. `T.Target` supplies a score to maximize and `T.Feature` marks
a user-defined feature.

```go
func (f *Failure) Error() string
func (in Input) Patch(i int, v uint64) ([]byte, bool)
func (in Input) PatchBytes(i int, b []byte) ([]byte, bool)
func (o Outcome) String() string
func NewT(tb testing.TB, data []byte) *T
func (t *T) Cleanup(f func())
func (t *T) Errorf(format string, args ...any)
func (t *T) Fatalf(format string, args ...any)
func (t *T) Feature(kind string, key uint64)
func (t *T) Helper()
func (t *T) Logf(format string, args ...any)
func (t *T) Name() string
func (t *T) RecordArgs(args string)
func (t *T) Rejectf(format string, args ...any)
func (t *T) Target(score float64, label string)
func (t *T) TempDir() string
```

## Packages by task

| Package | Use | Example |
| --- | --- | --- |
| `model` | Draw once, apply to two states with `Op` or `Do`, compare projections with `EqualFunc` | [Ledger](../transferledger/README.md) |
| `faults` | Interpose a `ReadWriter` or `Conn` | [Frames](../framedstream/README.md) · [RPC](../netframe/README.md) |
| `budget` | Check allocations with `Alloc` or balance acquisition and release with `Ledger` | [Decoder](../boundedrecord/README.md) · [Pool](../leasepool/README.md) |
| `stats` | Count applied and rejected operations with `Wrap` | [Cache](../ttlcache/README.md) |
| `corpus` | Read, save or audit Go corpus files | [Seed checks](field-guide/03-negative-controls.md) |
| `repro` and `splice` | Write a Go replay test or cross two tapes at operation boundaries | [Log](../walstore/README.md) |
| `sched` and `linear` | Release workers and check histories against a sequential rule | [Queue](../workqueue/README.md) |
| `tlaplus` and `history` | Check a trace against a spec or write and read JSONL events | [Log spec](../walstore/README.md) |
| `regexgen` | Build a string generator with `Matching` | `go doc github.com/tmc/fuzztape/regexgen.Matching` |
| `extcoverage` | Mark foreign counters in a generated table | [Native feedback](fuzzing-c-libraries.md) |

## Test flags

Place the package before custom flags, as in
`go test -count=1 -v ./walstore -run '^TestStore$' -fuzztape.seed=1`.

| Flag | Effect |
| --- | --- |
| `-fuzztape.seed=1` or `-fuzztape.seed=name` | Repeat a search using an integer or a seed derived from the test name. |
| `-fuzztape.replay` | Supply a token for one test. |
| `-fuzztape.report` | Append JSONL records. For mixed packages, set `FUZZTAPE_REPORT` to an absolute path. |
| `-fuzztape.shrink=bytes` | Use byte shrinking. |
| `-fuzztape.subtests` | Expose individual random cases as subtests. |
| `-fuzztape.failures=all` | Continue after distinct failures where supported. Bubble and fail-fast runs stop early. |

## Command line

From a module using the candidate, run `go run github.com/tmc/fuzztape/cmd/fuzztape list`.
Replace `list` with a command below. Discovery respects build constraints
and skips nested modules.

| Command | Purpose |
| --- | --- |
| `list` | Print package and target pairs. |
| `matrix` | Emit a JSON matrix for CI. |
| `run -time 60s` | Budget one minute per target. |
| `test ./...` | Run Go tests with the command's toolchain overlays. |
| `overlay dir` | Write overlay files to a directory. |
| `covgen` | Generate a Go coverage table for a foreign build. |
