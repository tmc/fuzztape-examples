---
title: "03. Negative-Control Canaries"
description: "Why a green fuzz run and a saved seed are not proof of coverage, and how canarytest.CheckDual, canarytest.HasShape, stats.Report.Check, and corpus.Audit verify your test suite."
---

A green fuzz run proves only that your test did not fail. It does not prove that your oracle can detect a bug, that your generators reach the interesting states, or that your committed regression seeds still decode to the sequence they did last month.

This repository treats test-suite validity as code under test, using three gates: negative-control canaries, op-frequency stats, and corpus audits.

## Why a saved seed alone is theater

A `fuzztape` corpus file is raw bytes. Whenever you add an op, change a weight, or upgrade a decoder (for example, `fuzztape v0.3.0` changed `Tape.IntN`), the same bytes can silently decode to a harmless sequence. The test keeps passing, and the regression check is dead.

In [`walstore/README.md`](../../walstore/README.md), moving `short_write` to `faults.ShortWriteOp` changed how prefix lengths were drawn. The old seed `corpus-a7b3dcae2a408420` still decoded to `short_write delete put reopen` — and stopped failing when `skip-short-repair` was planted. Only a negative control catches that.

## Dual-gate negative controls with `canarytest`

A negative control plants a known bug back into the SUT and proves two things: the machine can *discover* the bug organically from random inputs, and the same shrunk input fails on the mutant while passing on the fixed code.

[`internal/canarytest/canarytest.go`](https://github.com/tmc/fuzztape-examples/blob/main/internal/canarytest/canarytest.go) packages this without scraping log text. It re-executes the test binary in a fresh `t.TempDir()` (`canarytest.Discover`), verifies the child exited with status 1 and saved exactly one seed, and replays that seed in-process through `Machine.Exec`:

```go
func CheckDual[S any](t *testing.T, fixed, mutant fuzztape.Machine[S], data []byte, phases ...fuzztape.Phase) fuzztape.Result {
	t.Helper()
	if r := Exec(t, fixed, data); r.Failure != nil {
		t.Fatalf("fixed machine failed %v in %s: %s", OpNames(r), r.Failure.Phase, r.Failure.Message)
	}
	r := Exec(t, mutant, data)
	if r.Failure == nil {
		t.Fatalf("mutant passed %v", OpNames(r))
	}
	if len(phases) > 0 && !slices.Contains(phases, r.Failure.Phase) {
		t.Fatalf("mutant failure phase = %s, want one of %v: %s", r.Failure.Phase, phases, r.Failure.Message)
	}
	return r
}
```

In [`transferledger/canary_test.go`](https://github.com/tmc/fuzztape-examples/blob/main/transferledger/canary_test.go), `TestTransferCanary` pairs `CheckDual` with `HasShape` to assert that the discovered sequence has the shape the bug requires without pinning the shrinker's exact bytes:

```go
data := canarytest.Discover(t, canaryEnv, "discover", "TestTransferCanary", "FuzzTransfers", "-fuzztape.seed=1")
r := canarytest.CheckDual(t, machine(false), machine(true), data, fuzztape.PhaseCheck)
if !canarytest.HasShape(canarytest.OpNames(r), []string{"create", "transfer"}, true) {
	t.Errorf("shrunk ops %v lack shape [create, transfer]", canarytest.OpNames(r))
}
```

[`walstore/canary_test.go`](https://github.com/tmc/fuzztape-examples/blob/main/walstore/canary_test.go) runs six such canaries in 0.29s on every `go test ./walstore`, covering `skip-tail-truncate`, `skip-roll-sync`, `skip-short-repair`, `skip-record-len-check`, and the TLA+ spec machine.

<Note>
`canarytest.GuardChildDir` fails immediately if `testdata/fuzz/<corpus>` exists in the working directory. Always isolate canary children in `t.TempDir()` so a planted bug never pollutes your committed corpus.
</Note>

## Proving ops actually fire: `stats.Report.Check`

An op whose `When` predicate is always false, or a fault injector that never fires, leaves zero-coverage dead weight in a machine. `stats.Wrap` counts every applied op and `report.Check(t)` fails the test if any op never ran.

In [`walstore/stats_test.go`](https://github.com/tmc/fuzztape-examples/blob/main/walstore/stats_test.go), `TestStatsOpFrequency` goes one step further and checks domain-specific milestones alongside `report.Check(t)`:

```go
wrapped, report := stats.Wrap(ops)
m := storeMachine
m.Ops = wrapped
m.Name = "" // count only the random cases, not the saved corpus

m.Run(t, 2000)
report.Check(t)

if rollovers < 10 {
	t.Errorf("multi-segment rollovers = %d in 2000 cases, want >= 10", rollovers)
}
if nonEmptyCuts < 10 {
	t.Errorf("non-empty crash truncations = %d in 2000 cases, want >= 10", nonEmptyCuts)
}
```

Setting `m.Name = ""` ensures the counters measure random exploration rather than replayed corpus seeds.

## Auditing committed seeds: `corpus.Audit`

`corpus.Audit(t, machine, dir)` decodes every seed in `dir` and flags empty sequences, duplicate decoded sequences, or unreadable files. In [`walstore/corpus_test.go`](https://github.com/tmc/fuzztape-examples/blob/main/walstore/corpus_test.go), `TestCorpusAudit` combines `corpus.Audit` with per-seed pins: each seed must decode to its expected op list, pass on the fixed store, and fail in the expected phase and op index when its bug is planted.

```go
if findings := corpus.Audit(t, storeMachine, "testdata/fuzz/FuzzStore"); len(findings) > 0 {
	t.Errorf("FuzzStore corpus audit findings: %v", findings)
}
```

Together, the three checks close the loop: `stats.Report.Check` proves the generator reaches every path, `canarytest` proves the oracle fires when the path is broken, and `corpus.Audit` proves saved seeds stay alive over time.

## Further reading

- Canary harness implementation: [`internal/canarytest/canarytest.go`](https://github.com/tmc/fuzztape-examples/blob/main/internal/canarytest/canarytest.go)
- Previous: [02. Why Your Reference Model Is Tautological](02-tautological-models.md) | Next: [04. Killing Flaky Concurrency with synctest](04-synctest-dpor.md)
