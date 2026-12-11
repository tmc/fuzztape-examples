---
title: Quickstart
description: Run fuzztape on your own Go repository in 30 seconds, install v0.4.0, and climb the three-rung stateful fuzzing ladder.
---

## 30-second zero-import start

You do not need to edit `go.mod` to try the `fuzztape` runner on an existing Go repository. Any module that already has `Fuzz*` targets works immediately:

```sh
go run github.com/tmc/fuzztape/cmd/fuzztape@v0.4.0 list
go run github.com/tmc/fuzztape/cmd/fuzztape@v0.4.0 run -time 30s
```

`go test -fuzz` only runs one target in one package per invocation. The `fuzztape` CLI discovers every `Fuzz*` target in the current module and gives each one its own bounded budget.

## Requirements & install

- **Go version floor:** Go **1.26+** (`testing/synctest` bubbles and deterministic scheduler support rely on Go 1.26 standard library APIs).
- **Zero third-party dependencies:** `github.com/tmc/fuzztape` depends only on the Go standard library.

Add `fuzztape` to your module:

```sh
go get github.com/tmc/fuzztape@v0.4.0
```

## The 3-rung ladder

Climb these three examples in order. Each rung adds one new idea on top of the previous one.

### Rung 1: Typed fuzzing & I/O faults (`framedstream` — 30s)

Start with [framedstream](../framedstream/README.md) ([machine_test.go](https://github.com/tmc/fuzztape-examples/blob/main/framedstream/machine_test.go)). It wraps an `io.ReadWriter` in `faults.ReadWriter` so the tape drives short writes and read errors, then checks exact byte conservation on retry:

```go
// NewRecordedOp draws a message from the tape, records a readable label for
// failure traces (e.g. append("A")), and runs the op against the stream.
var appendOp = fuzztape.NewRecordedOp(
	"append",
	func(t *fuzztape.Tape) []byte { return t.Bytes(maxMessage + 1) }, // +1 exercises oversized rejection
	func(p []byte) string { return strconv.Quote(string(p)) },
	func(t *fuzztape.T, s *streamState, p []byte) {
		if got := s.w.append(p); got != expectedAppendErr(s, p) {
			t.Fatalf("append error: got %v", got)
		}
	},
)
```

Run it:

```sh
go test -v ./framedstream/
go test -run '^$' -fuzz '^FuzzFramedStream$' -fuzztime 10s ./framedstream/
```

### Rung 2: First stateful `Machine` (`transferledger` — 2m)

Next, open [transferledger](../transferledger/README.md) ([machine_test.go](https://github.com/tmc/fuzztape-examples/blob/main/transferledger/machine_test.go)). It pairs the system under test with a simple reference model via `model.Pair`, drives both `TestTransfers` and `FuzzTransfers` over one shared corpus, and checks total-supply conservation:

```go
// Pair the real ledger with a reference model tracking expected balances.
type state = model.Pair[*ledger, *ledgerModel]

m := fuzztape.Machine[state]{
	Name:   "FuzzTransfers", // shares testdata/fuzz/FuzzTransfers/ between Test and Fuzz
	MaxOps: 24,
	Init:   model.Init(newLedger, newLedgerModel),
	Ops:    []fuzztape.Op[state]{createOp, transferOp},
	Check: func(t *fuzztape.T, s state) {
		// Total supply must be conserved and every account balance must match.
		if totalBalance(s.SUT) != s.Model.initialTotal {
			t.Errorf("balance conservation violated")
		}
		if !maps.Equal(s.SUT.Balances(), s.Model.Balances()) {
			t.Fatalf("balances diverged: got %v, want %v", s.SUT.Balances(), s.Model.Balances())
		}
	},
}
```

Run both the deterministic test and the fuzzer:

```sh
go test -v -run '^TestTransfers$' -fuzztape.seed=1 ./transferledger/
go test -run '^$' -fuzz '^FuzzTransfers$' -fuzztime 10s ./transferledger/
```

### Rung 3: Real system walkthrough (`walstore` — 5m+)

Finally, read [walstore](../walstore/README.md) ([machine_test.go](https://github.com/tmc/fuzztape-examples/blob/main/walstore/machine_test.go)). It combines a crash-prefix oracle (`logModel.recover`), `fuzztape.OpOver` for rejection-free operations on live keys, `Bubble: true` for goroutine-leak detection, a TLA+ specification ([WAL.tla](https://github.com/tmc/fuzztape-examples/blob/main/walstore/testdata/WAL.tla)), and `repro.WriteFile` regression generation:

```go
type state = model.Pair[*store, *logModel]

var storeMachine = fuzztape.Machine[state]{
	Name:   "FuzzStore",
	Bubble: true, // isolate each case inside a testing/synctest bubble
	Init:   model.Init(openStore, newLogModel),
	Ops: []fuzztape.Op[state]{
		putOp,
		deleteOp,
		getOp,
		syncOp,
		reopenOp,
		// OpOver picks only from currently live keys, avoiding wasted rejections.
		fuzztape.OpOver("delete_live", liveKeys, deleteLiveOp),
		crashOp,
	},
	Check: func(t *fuzztape.T, s state) {
		// Compare live keys in the store against the reference model after every op.
		if !maps.Equal(s.SUT.Keys(), s.Model.Live) {
			t.Fatalf("diverged: got %v, want %v", s.SUT.Keys(), s.Model.Live)
		}
	},
}
```

Run `walstore`, its corpus audit, and its subprocess negative-control canaries:

```sh
go test -v -run '^TestStore$' -fuzztape.seed=1 ./walstore/
go test -v -run '^TestCanary$|^TestCorpusAudit$' ./walstore/
```

## Next steps

- Read [Field Guide 01: The 4-Op Bug](field-guide/01-four-op-bug.md) to see why single-state invariants miss multi-step sequences.
- Browse the [API Reference & Capability Tour](api-reference.md) for every package in `fuzztape v0.4.0`.
- See [Compare & FAQ](compare.md) for how `fuzztape` compares architecturally to `go test -fuzz`, `rapid`, and `hegel-go`.
