---
title: Oracles, Linting & Core Tools
description: Pure-Go root packages in fuzztape-ext for anti-vacuity, temporal properties, linearizability, flakiness, and synctest networking.
---

These packages live in the root [`github.com/tmc/fuzztape-ext`](https://github.com/tmc/fuzztape-ext) module.
Check that module's current dependency list before adopting one.

## `mutant`: anti-vacuity mutation checks

A green property test can mean the system is right, or that the invariant is too weak to fail. `mutant` runs your `fuzztape.Machine` against both the real system and one or more planted bugs over the same pseudo-random inputs, reporting kill rate, surviving plants, and the shortest failing prefix tape for each kill.

```go
rep := mutant.Score(m, 200, 1,
	mutant.Plant[state]{Name: "skip-dedup", Machine: buggyMachine},
)
mutant.Require(t, m, 200, 1, plants...)
```

- **Use when:** writing any new `Machine` or tightening an existing `Check` function.
- **Pairs with:** [Negative Controls](../field-guide/03-negative-controls.md).

## `ltl`: linear temporal properties

`ltl` checks temporal formulas over the sequence of state snapshots observed after each op in `Machine.Check`. Build formulas from state predicates (`Now`) and operators (`Always`, `Eventually`, `Next`, `Implies`), then step a `Monitor` by formula progression:

```go
busy := ltl.Now("busy", func(s state) bool { return s.Busy })
idle := ltl.Now("idle", func(s state) bool { return !s.Busy })
mon := ltl.NewMonitor(ltl.Always(
	ltl.Implies(busy, ltl.Eventually(idle).Within(2)),
))

// Inside Machine.Check:
if err := mon.Observe(extract(s)); err != nil {
	t.Fatalf("%v", err)
}
```

Because a fuzz case observes a finite prefix that the shrinker can cut shorter, `Monitor` fails only on a **bad prefix** (no continuation could satisfy the formula). Pending obligations do not false-fail short prefixes.

## `linearize`: concurrent history linearizability

`linearize` checks whether a recorded concurrent history of `(Call, Return)` operations is linearizable with respect to a sequential `Model[S, In, Out]`, using a stdlib-only Porcupine / Wing-and-Gong memoized search over linearized bitsets.

```go
ok, order := linearize.CheckWithOrder(model, ops)
// Or with a timeout/cancellation context:
ok, order, err := linearize.CheckContext(ctx, model, ops)
```

- **Use when:** testing lock-free structures, concurrent caches, or replicated services where multiple goroutines overlap.

## `distribution`: generator distribution checks

A single draw cannot reveal that a weighted choice is off by one or never picks its rarest arm. `distribution` runs Pearson's chi-squared test on observed outcome counts against exact expected probabilities, refusing samples with any expected count below 5 so it never emits a p-value it cannot stand behind.

```go
res := distribution.Check(t, counts, wantProbs, 0.01)
```

Each `Outcome[K]` records its observed frequency, target probability, and standard error over the sample size, stating how fine a skew the test could detect.

## `flaky`: nondeterministic replay & shrinking

When a failure does not reproduce 100% of the time, `flaky` runs a failing input or `ft1_` token across repeated trials (`Replay`, `ReplayToken`) to measure its reproduction `Rate` (`N/M`), and shrinks candidates only when they keep meeting a minimum hit rate (default 3 of 5 trials, with early stopping):

```go
rate, err := flaky.ReplayToken(m, token, 10)
res := flaky.Shrink(m, input, flaky.ShrinkOptions{Trials: 5, MinHits: 3})
```

## `decay`: static suite-decay linting

`decay` scans Go test files with `go/ast` (without compiling or running tests) to flag three classes of silent test rot:

- `UncheckedMachine`: a `fuzztape.Machine` literal with no `Check` field.
- `ZombieSuspect`: a `Test*` function with no reachable failure path (`testing.TB` error/fatal call, local assertion helper, or delegated `TB`).
- `DeletedTest`: a `Test*` function removed in a git commit (`ScanCommit`) whose target symbol was not also removed.

## `suitehealth`: coverage stability & overlap

`suitehealth` uses Go's `-covermode=set` to run selected or git-changed tests (`ChangedTests`) `R` times (default `DefaultRuns = 3`):

1. **Flake detection:** flags any test whose covered basic-block set changes across runs.
2. **Overlap summary:** reports covered, unique, and shared blocks per test (strictly informational; never recommends deleting a test without `mutant`-kill evidence).

## `pipenet`: virtual-time HTTP inside `testing/synctest`

A real TCP listener blocks in the OS network poller outside a `testing/synctest` bubble, so virtual time never advances. `pipenet.Listener` serves HTTP over `net.Pipe` connections whose reads, writes, and deadlines are channel/timer operations inside the bubble. `DrawFault` draws mid-stream disconnects, small chunks, and delays from a `*fuzztape.Tape`, and `EventReader` parses SSE streams.

```go
fault := pipenet.DrawFault(t.Tape, 256, 32, 5*time.Second)
```

## `timeline`: generic schedule-then-run primitive

`timeline` factors out the up-front schedule drawing shared by `temporaltest`, `controllertest`, and `authztest`. `Draw` and `DrawSlice` consume all tape randomness up front into a shrink-friendly schedule with optional monotonic virtual timestamps and readable timeline formatting.

## `difftest`, `runreport`, and `tapeview`

- `difftest`: compares a candidate implementation against a reference on generated inputs, distinguishing a genuine mismatch from an unstable reference.
- `runreport`: reads the `-fuzztape.report` JSONL file into typed records and health counts.
- `tapeview`: records executions with byte offsets and operation outcomes for inspection in `fuzztape-view`.

## `shims/hegel`: drop-in `hegel-go` compatibility shim

Swap `hegel.dev/go/hegel` for `github.com/tmc/fuzztape-ext/shims/hegel` to run existing `hegel-go` (`v0.10.x`) property and stateful tests on `fuzztape`'s pure-Go engine with choice-level shrinking, corpus persistence, and zero native FFI. For new Go tests, prefer `github.com/tmc/fuzztape` directly.

## Run focused checks

From a `github.com/tmc/fuzztape-ext` checkout (not the `fuzztape-examples` root):

```sh
go test -count=1 ./mutant ./timeline ./ltl
```

Expected passing packages on Go 1.26:

```text
ok  github.com/tmc/fuzztape-ext/mutant
ok  github.com/tmc/fuzztape-ext/timeline
ok  github.com/tmc/fuzztape-ext/ltl
```

The package tests are the executable contract. The snippets on this page show
shape and intent. Confirm signatures against the checkout you import because
experimental APIs can move between commits.
