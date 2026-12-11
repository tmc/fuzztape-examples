---
title: "01. Four-Op Sequence Bugs"
description: "Why sequence bugs like put, crash, put, reopen defeat single-state assertions, how choice-tape shrinking minimizes them, and how repro.WriteFile turns a seed into a Go test."
---

Every storage engine has a unit test for `Put`, a unit test for `Get`, and a unit test for crash recovery. None of them catch a store that loses acknowledged writes only after a crash *and* a second reopen.

Consider `walstore.Open` in [`walstore/store.go`](https://github.com/tmc/fuzztape-examples/blob/main/walstore/store.go). Replay scans each segment and stops at the first torn record at the end of the last segment. The bug is omitting one call: truncating the torn tail away.

```go
if last && off < size && !skipTailTruncate {
	if err := vol.Truncate(name, off); err != nil {
		return nil, fmt.Errorf("walstore: repair %s: %w", name, err)
	}
	size = off
}
```

Leave out that `Truncate`, and every single-step invariant still holds:

1. `put`: writes a valid record to the log and updates the in-memory map.
2. `crash`: tears the unsynced tail; `Open` stops at the torn record and returns a valid prefix.
3. `put`: appends a new record behind the torn bytes and updates the in-memory map. `Get` sees it.
4. `reopen`: replays from offset 0, stops at the old torn bytes, and drops the record from step 3.

The store is self-consistent after ops 1, 2, and 3. The bug lives only in the sequence `put -> crash -> put -> reopen`.

## Driving sequences from a choice tape

A `fuzztape.Machine` turns a flat `[]byte` fuzz input into a bounded sequence of typed operations. Reads from `fuzztape.Tape` move strictly front-to-back, and reads past the end return zero values. Because `storeMachine` in [`walstore/machine_test.go`](https://github.com/tmc/fuzztape-examples/blob/main/walstore/machine_test.go) draws segment sizes from 8 to 48 bytes and keys from `a` through `d`, rollover and key collisions happen in a handful of ops rather than millions.

```go
var storeMachine = fuzztape.Machine[pair]{
	Name:   "FuzzStore", // shares testdata/fuzz/FuzzStore/ across Test and Fuzz
	Bubble: true,        // runs each case in a testing/synctest bubble
	Init: model.Init(
		newStoreUnderTest,
		func(t *fuzztape.T) *logModel { return newLogModel() },
	),
	Ops: []fuzztape.Op[pair]{
		putOp, deleteOp, getOp, syncOp, reopenOp, deleteLiveOp, crashOp,
	},
	// After every op, verify the live store matches the reference model.
	Check: model.EqualFunc(
		func(s *storeUnderTest) map[string]string { return s.snapshot() },
		func(m *logModel) map[string]string { return m.live },
		maps.Equal,
	),
}
```

When `skip-tail-truncate` is planted and `storeMachine.Run` runs with `-fuzztape.seed=5`, it fails on case 4 after 17 ops. Because each operation consumes a contiguous slice of the tape, the shrinker can delete whole op slices and bisect drawn values without knowing anything about `walstore`. The failing random input shrinks to 4 ops:

```text
--- FAIL: TestCanary/seed/fuzztape-067c7df4c396158 (0.00s)
    model.go:97: state diverged: system under test map[], model map[c:He+]
    machine.go:302: fuzztape: op sequence (4 ops):
        	delete
        	crash
        	put
        	reopen
```

<Note>
Shrinking does not always reach a single global minimum. Removing an earlier op shifts the bytes later ops draw, such as where `crash` cuts a segment, so different seeds land on different 4-op or 5-op witnesses. Pin exact sequences in committed corpus seeds; check op shapes in discovery tests.
</Note>

## Turning a seed into a standalone regression test

A corpus file under `testdata/fuzz/FuzzStore/` is replayed automatically by `go test`, but code reviewers reading a bug-fix PR cannot read raw tape bytes. `fuzztape/repro` emits a gofmt-canonical Go test with the decoded op sequence in comments.

From `TestRepro` in [`walstore/corpus_test.go`](https://github.com/tmc/fuzztape-examples/blob/main/walstore/corpus_test.go):

```go
rt := repro.Test{
	Package: "walstore_test",
	Name:    "TestBug1Repro",
	Machine: "storeMachine",
	Data:    seed,
	Ops:     ops,
}
if err := repro.WriteFile(filepath.Join(dir, "repro_test.go"), rt); err != nil {
	t.Fatal(err)
}
```

The generated file calls `storeMachine.Replay(t, data)` with the hex-encoded seed and the decoded op list (`//	put`, `//	crash`, `//	put`, `//	reopen`) at the top. It needs no fuzzer flags, no external fixture files, and runs in under a millisecond under `go test -run=^TestBug1Repro$`.

<Tip>
Keep both: commit the corpus seed so `go test -fuzz` starts from known failure shapes, and generate a `repro.WriteFile` regression test when a bug fix deserves a readable, permanent test name in the PR diff.
</Tip>

## Further reading

- Full walkthrough and real failure traces: [walstore README](../../walstore/README.md)
- Next: [02. Why Your Reference Model Is Tautological](02-tautological-models.md)
