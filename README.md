---
title: Overview
description: Stateful fuzzing and deterministic simulation in plain go test with zero third-party dependencies, shared corpora, and standalone regression tests.
---

Stateful fuzzing and deterministic simulation in plain `go test`. Zero third-party dependencies; one tape corpus shared by `go test` and `go test -fuzz` that shrinks chaotic bytes to minimal named operations and standalone Go regression tests.

**stdlib only (0 deps)** · **Go 1.26+** · **`fuzztape v0.4.0`** · [GitHub](https://github.com/tmc/fuzztape) · [pkg.go.dev](https://pkg.go.dev/github.com/tmc/fuzztape)

## One machine, shared corpus, 4-op shrink

Define a state machine once in plain Go and drive it with both `TestStore` and `FuzzStore` over the same `testdata/fuzz/` corpus ([walstore/machine_test.go](https://github.com/tmc/fuzztape-examples/blob/main/walstore/machine_test.go)):

```go
// A Machine turns a flat []byte tape into a sequence of typed ops.
// model.Pair runs the real WAL store alongside a small in-memory reference.
var storeMachine = fuzztape.Machine[pair]{
	Name:   "FuzzStore", // shares testdata/fuzz/FuzzStore/ between Test and Fuzz
	Bubble: true,        // runs each case in a testing/synctest bubble
	Init: model.Init(
		newStoreUnderTest,
		func(*fuzztape.T) *logModel { return newLogModel() },
	),
	Ops: []fuzztape.Op[pair]{
		// model.Op draws one argument from the tape and applies it to both SUT and model.
		model.Op("put", genKeyValue, putSUT, putModel),
		model.Op("delete", genKey, deleteSUT, deleteModel),
		{Name: "reopen", Apply: reopenOp}, // close and replay the WAL from disk
		{Name: "crash", Apply: crashOp},   // tear unsynced bytes and check prefix recovery
	},
	// Runs after every op to verify the live store still matches the reference map.
	Check: model.EqualFunc(
		func(s *storeUnderTest) map[string]string { return s.snapshot() },
		func(m *logModel) map[string]string { return m.live },
		maps.Equal,
	),
}

func FuzzStore(f *testing.F) { storeMachine.Fuzz(f) }       // coverage-guided fuzzing
func TestStore(t *testing.T) { storeMachine.Run(t, 2000) }  // deterministic replay + 2000 cases
```

When a planted crash-recovery bug in `walstore` leaves a torn tail behind in a segment, a 95-byte random input collapses to four named operations:

```text
95 random bytes -> 4 named ops:
    put
    crash
    put
    reopen   <-- FAIL: walstore: replay seg-000000.log at offset 0: walstore: corrupt record
```

<Tip>
**Zero lock-in:** `repro.WriteFile` turns any failing tape into a gofmt-formatted Go regression test with the shrunk operation trace in comments, and because the minimal sequence is just plain calls on your own types (`Put`, `Crash`, `Put`, `Open`), a transcribed regression test outlives `fuzztape` completely:

```sh
go mod edit -droprequire github.com/tmc/fuzztape && go test -run TestRegression
```
</Tip>

## Start here: the 3-rung progression

Climb the three rungs in order to go from typed byte-stream fuzzing to crash-safe storage simulation:

<CardGroup cols={3}>
<Card title="1. framedstream (30s)" href="framedstream/README.md">
Typed generators, partial I/O fault injection (`faults.ReadWriter`, `ShortWrite`), and exact byte conservation on retry.
</Card>
<Card title="2. transferledger (2m)" href="transferledger/README.md">
First stateful `Machine` with `model.Pair`, comparing `When` vs. `OpOver` vs. `T.Rejectf`, and checking total-supply conservation.
</Card>
<Card title="3. walstore (5m+)" href="walstore/README.md">
Crash-safe WAL with a prefix recovery oracle, TLA+ specification (`WAL.tla`), allocation budgets, and `repro` regression generation.
</Card>
</CardGroup>

## The `walstore` git-history walkthrough

`main` is green and targets `github.com/tmc/fuzztape v0.4.0`. The repository's commit history is an executable walkthrough (`introduce -> reproduce -> fix`):

```sh
git log --reverse -p
```

The historical commits that add a seed are red on purpose: that is the commit where the bug is reproducible, and the next commit fixes it.

In `walstore`, a crash part way through a record leaves a torn tail. Replay stopped there correctly, but the segment kept its full length, so the next `put` appended *after* the torn bytes and every later `Open` stopped at the same spot. No single-state invariant catches it — the store is self-consistent at every step until the fourth operation (`put`, `crash`, `put`, `reopen`).

<Accordion title="Historical v0.3.0 walkthrough output (commit 2bdd69f)">
At the original reproduction commit (`2bdd69f`), the saved seed replays with `fuzztape v0.3.0` as follows:

```text
--- FAIL: TestStore/seed/fuzztape-dfe855a09949204
    reopen: walstore: replay seg-000000.log at offset 0: walstore: corrupt record
    fuzztape: op sequence (4 ops):
        put
        crash
        put
        reopen
```

The final `reopen` is the failing operation. In bytes: a 9-byte record cut to 6, then a `put` appending at offset 6, then an `Open` that cannot parse the 15 bytes that result.

After `storeMachine` evolved (`delete_live` moved to `OpOver`), the current seed was regenerated as [`walstore/testdata/fuzz/FuzzStore/corpus-cd50428ab55ad029`](https://github.com/tmc/fuzztape-examples/blob/main/walstore/testdata/fuzz/FuzzStore/corpus-cd50428ab55ad029), pinned by `TestCorpusAudit` in [`walstore/corpus_test.go`](https://github.com/tmc/fuzztape-examples/blob/main/walstore/corpus_test.go).
</Accordion>

## Run the suite

```sh
go test -race ./...                              # root-module tests, canaries, and saved seeds
go test -v -run '^TestStore$' -fuzztape.seed=1 ./walstore/
go run github.com/tmc/fuzztape/cmd/fuzztape@v0.4.0 list
go run github.com/tmc/fuzztape/cmd/fuzztape@v0.4.0 run -time 30s
```

Every package pairs its fixed implementation with isolated subprocess negative-control canaries (`TestCanary`) that plant a real bug, let `Machine.Run` discover and shrink a failing tape organically, and verify with `Machine.Exec` that the shrunk tape fails on the mutant and passes on the fix.

## Where to go next

- **[Quickstart](docs/quickstart.md)** — Run `fuzztape` on your own repo in 30 seconds and walk through the 3-rung ladder with inline Go code.
- **[Field Guide: The 4-Op Bug](docs/field-guide/01-four-op-bug.md)** — Four short craft essays on sequence bugs, non-tautological models, negative-control canaries, and `testing/synctest` + DPOR.
- **[API Reference & Capability Tour](docs/api-reference.md)** — Complete 16-row map of `fuzztape v0.4.0` APIs, CLI flags, and `pkg.go.dev` links.
- **[Compare & FAQ](docs/compare.md)** — Architectural comparison against `go test -fuzz`, `pgregory.net/rapid`, and `hegel-go`, plus common questions.
- **[Fuzzing C & Swift Libraries](docs/fuzzing-c-libraries.md)** — Decision tree for libFuzzer + `Machine.Exec` across Go, C, and Swift.
