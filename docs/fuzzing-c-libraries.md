---
title: Fuzzing C Libraries
description: Compare four arrangements for fuzzing stateful C libraries from Go with fuzztape, from native go test -fuzz to combined libFuzzer and pinned-overlay C coverage.
---

Go programs lean on C libraries constantly — parsers, codecs,
storage engines, crypto. Testing that C from Go is attractive: Go has
the better test harness, the reference implementations to compare
against, and `go test`. But two things get in the way:

1. **Coverage stops at the cgo boundary.** `go test -fuzz` guides
   itself by Go branch counters. The moment execution enters C, the
   fuzzer flies blind: it cannot tell an input that penetrated five
   states deep into the C library from one the C code rejected
   immediately.

2. **Interesting C bugs are stateful.** A single `Parse(bytes)` call
   is easy to fuzz. Real bugs live in *sequences* — open, then
   authenticate, then stage, then revoke, then commit — and raw fuzz
   bytes don't naturally encode "a sequence of typed operations."

[fuzztape](https://github.com/tmc/fuzztape) solves the second problem
in a way that composes with every available answer to the first.

## Module status & requirements

| Module | Tier | OS | Toolchain | ASan/UBSan | Bare `go test`? |
| --- | --- | --- | --- | --- | --- |
| [c-libfuzzer](../c-libfuzzer/README.md) | Practical (Arrangement B) | Linux, macOS | Stock Go + LLVM clang | Yes (C side) | Yes (`go test -race ./...`) |
| [combined-libfuzzer](../combined-libfuzzer/README.md) | Practical (Arrangement C) | Linux, macOS | Stock Go (`-d=libfuzzer`) + LLVM clang | No | Yes (`go test -race ./...`) |
| [ccoverexample](../ccoverexample/README.md) | Research Prototype (Arrangement D) | Linux, macOS | Stock Go (deterministic tests & `budget.Ledger`) or pinned Go overlay (live C feedback) | No | No (run `./scripts/test-local.sh`) |
| [swiftcoverexample](../swiftcoverexample/README.md) | Research Prototype (Arrangement D) | macOS only | Xcode Swift + pinned Go overlay (live feedback) | No | No (run `./scripts/check-controls.sh`) |

## The tape: bytes in, operation sequences out

A `fuzztape.Tape` reads a flat fuzz input as a sequence of typed
decisions — bytes, bools, bounded ints, choices. Reads are strictly
front-to-back and reads past the end return zero values, so *every*
input decodes to a valid operation sequence, and truncating the input
truncates the behavior:

```text
fuzz input:   [ 00 | 01 | 00 | 02 | 00 | 03 ]
                │    │    │    │    │    │
tape reads:   IntN(1)│  IntN(1)│  IntN(1)│
                     Byte()    Byte()    Byte()
decoded ops:  step(1)   step(2)   step(3)
```

The engine mutating those bytes — whether Go's native fuzzer or
libFuzzer — knows nothing about the decoding. It doesn't need to:
because consumption is front-to-back, the engine's byte-level
minimizer shrinks decoded values and shortens operation sequences
"for free," and its corpus files remain replayable tapes.

For stateful testing, `fuzztape.Machine` packages the loop: each
input decodes to a bounded op sequence applied to a fresh system
under test (or a `model.Pair` comparing C against a Go reference),
with an invariant checked after every step:

This excerpt uses the helpers in
[ccoverexample/machine_test.go](https://github.com/tmc/fuzztape-examples/blob/main/ccoverexample/machine_test.go).
`stepOp` compares the resulting C and Go states and records the input
byte with `NewRecordedOp`. The optional C-only oracle checks for a
commit after revocation.

```go
var machine = fuzztape.Machine[pair]{
	Name: "FuzzMachine",
	Init: initPair,
	Ops:  []fuzztape.Op[pair]{stepOp(func(t *fuzztape.Tape) byte { return t.Byte() })},
	Check: func(t *fuzztape.T, p pair) {
		if canaryEnabled {
			checkRevokedCommit(t, p)
		}
	},
	MaxOps: 8,
}

func FuzzMachine(f *testing.F) {
	// The canary needs five operations: open, authenticate, stage, revoke,
	// commit. The seed opens the transaction only. C feedback must retain
	// the four remaining C-only prefixes before it can reach the canary.
	f.Add([]byte{0, 1})
	machine.Fuzz(f)
}
```

Nothing about the ops being cgo calls is special. The machine drives
the C library exactly as it would a Go type, and the oracle is
whatever the C API can answer: an exported state predicate, a
checksum, or a Go reference implementation run alongside and compared
after every op.

That leaves problem 1 — who sees which coverage. There are three
working arrangements plus one research direction, and the tape is the
same in all of them.

## Arrangement A: native `go test -fuzz`, Go-side coverage only

```mermaid
flowchart LR
    E[go test -fuzz\nengine] -- mutates bytes --> T[fuzztape.Tape]
    T -- decoded ops --> H[Go harness\ninstrumented ✓]
    H -- cgo --> C[C library\nnot instrumented ✗]
    H -. Go branch feedback .-> E
    C -. no feedback .-> E
```

This is the machine above, unmodified: plain `go test -fuzz`, C
linked in via cgo. The fuzzer is guided only by branches in the Go
harness and the tape decoding. It still finds C bugs whose triggers
are *structurally* encoded on the Go side — wrong op orders, boundary
sizes, `IntN`'s deliberate skew toward 0, 1, n−1, and powers of two —
and every crash is a replayable, shrinkable tape in `testdata/fuzz`.

What it cannot do is *learn* C-internal state. A bug guarded by five
C-only transitions gives the engine no reason to retain the four-deep
prefix. Use this arrangement when the C surface is thin or when the
oracle (a Go reference model) is the point; it is the cheapest to set
up and keeps the full native UX: `testing.F`, seeds, corpus
management, `machine.Replay` for deterministic regression tests.

Worked examples you can run directly with bare `go test -race ./...`:
[c-libfuzzer](../c-libfuzzer/README.md) (`cd c-libfuzzer && go test -race ./...`)
and [combined-libfuzzer](../combined-libfuzzer/README.md)
(`cd combined-libfuzzer && go test -race ./...`) both run their
`fuzztape.Machine` harnesses under stock `go test` without extra link
flags. (The C-blind negative-control bug itself — gated behind
`CCOVER_CANARY=1` so default runs stay green — lives in
[ccoverexample/machine_test.go](https://github.com/tmc/fuzztape-examples/blob/main/ccoverexample/machine_test.go);
because `ccoverexample` compiles its C target into a separate archive
passed via `CGO_LDFLAGS`, run it with `./scripts/test-local.sh` rather
than bare `go test`.)

Stock Go also supports C resource-leak checking across cgo without any
overlay or libFuzzer build: [ccoverexample/budget_test.go](https://github.com/tmc/fuzztape-examples/blob/main/ccoverexample/budget_test.go)
uses `budget.Ledger.Check` (alongside `budget.Alloc` and `OpOver`) to
catch a C handle leak (`-DCCOVER_HANDLE_LEAK`) directly under
`./scripts/test-local.sh`.

## Arrangement B: libFuzzer drives, C coverage only

```mermaid
flowchart LR
    L[libFuzzer\nengine] -- bytes --> D[C driver\nLLVMFuzzerTestOneInput]
    D --> T[fuzztape.Tape\nin Go c-archive]
    T -- decoded ops --> H[Go harness\nnot instrumented ✗]
    H -- cgo --> C[C library\n-fsanitize=fuzzer ✓ + ASan/UBSan]
    C -. C edge feedback .-> L
    H -. no feedback .-> L
```

Invert the ownership: build the Go harness as a
`-buildmode=c-archive` library, let libFuzzer own the input loop, and
compile only the C under test with `-fsanitize=fuzzer,address,undefined`.
The tape still turns each libFuzzer input into an operation sequence —
one mutation can change both the parser bytes and the state
transitions that deliver them — but now the engine is guided by real
C edge coverage and gets AddressSanitizer/UBSan crash reports, which
Arrangement A cannot offer (Go's runtime and ASan don't compose in a
default build).

The cost: coverage of the *Go* decode logic is now invisible, and the
native `go test` UX is gone — corpus and crashes are libFuzzer's.

The [packet parser example](../c-libfuzzer/README.md) also uses the
same machine in Go tests. Its libFuzzer entry point calls
`parserMachine.Exec` and panics if the result reports a failure.
Four named [Go corpus seeds](https://github.com/tmc/fuzztape-examples/blob/main/c-libfuzzer/testdata/seeds) pin the
decoded operations across the two entry points.

## Arrangement C: libFuzzer drives, combined Go + C coverage

```mermaid
flowchart LR
    L[libFuzzer\nengine] -- bytes --> H["Go harness (c-archive)\n-d=libfuzzer ✓"]
    H --> T[fuzztape.Tape ✓]
    T -- decoded ops --> C[C library\n-fsanitize=fuzzer ✓]
    C -. C counters .-> L
    H -. Go counters .-> L
```

The Go compiler has a libFuzzer mode: built with
`-tags=libfuzzer,libfuzzer_carchive -gcflags=all=-d=libfuzzer`, Go code
carries the same inline 8-bit counters clang emits, and both modules
register with the one engine at startup.

<Accordion title="Historical v0.3.0 notes">

Historical `v0.3.0` build output:

```text
INFO: Loaded 2 modules   (6005 inline 8-bit counters): 21 [...], 5984 [...]
```

</Accordion>

The counter totals vary with the Go/fuzztape version and build. Progress in *either* language is retained: the tape decode
branches, the harness logic, and C edges all guide
the same corpus. The harness exports both `LLVMFuzzerInitialize` (so
the async c-archive Go runtime finishes registering its counters before
libFuzzer starts) and `LLVMFuzzerTestOneInput` directly from Go, using
the same tape format as `ccoverexample`. Each step consumes an
`IntN(1)` selector followed by the input byte. Selectors 0 through 3
consume one byte. Larger selectors also consume eight more, so only the
small selectors give a two-byte step.

This excerpt from [combined-libfuzzer/harness.go](https://github.com/tmc/fuzztape-examples/blob/main/combined-libfuzzer/harness.go)
calls the shared machine decoder. The C oracle runs after every step.

```go
//export LLVMFuzzerTestOneInput
func LLVMFuzzerTestOneInput(data *C.uint8_t, size C.size_t) C.int {
	var input []byte
	if size > 0 {
		input = unsafe.Slice((*byte)(unsafe.Pointer(data)), int(size))
	}
	if f := fuzzMachine.Exec(input).Failure; f != nil {
		panic(f.Message)
	}
	return 0
}
```

Arrangement C omits ASan/UBSan because the Go runtime manages its own
heap, goroutine stacks, and signal handlers, which conflict with
AddressSanitizer's shadow memory and interceptors when `-d=libfuzzer`
Go code is linked into an ASan-instrumented binary. When C
memory-safety sanitizers are required, use Arrangement B (where Go
remains uninstrumented and C owns the sanitizer runtime) or run ASan
against the C library standalone.

Against the same planted five-transition C bug that defeats
Arrangement A, this finds and minimizes a crashing tape in seconds on
a stock released toolchain. The trade-offs are Arrangement B's (no
`testing.F`, libFuzzer corpus) plus a reliance on undocumented but
OSS-Fuzz-proven internals (`-d=libfuzzer`, the `libfuzzer` tag), and
on a clang that ships libFuzzer's runtime (Apple's Xcode clang does
not; use LLVM from Homebrew).

The [combined libFuzzer example](../combined-libfuzzer/README.md)
walks through the build. [harness_test.go](https://github.com/tmc/fuzztape-examples/blob/main/combined-libfuzzer/harness_test.go)
checks replay and the C oracle.

## Arrangement D (research): native Go fuzzer, C counters appended

```mermaid
flowchart LR
    E[go test -fuzz\nengine] -- bytes --> T[fuzztape.Tape ✓]
    T -- ops --> H[Go harness ✓]
    H -- cgo --> C[C library\ntrace-pc-guard ✓]
    C --> R[C recorder\nfixed 256-byte vector]
    R -. appended to Go\ncoverage vector .-> E
    H -. Go feedback .-> E
    style R stroke-dasharray: 5 5
```

The missing quadrant — keep the full native `go test -fuzz` UX *and*
see C coverage — is not supported by any released toolchain. The
`ccoverexample/` experiment shows it needs only a ~40-line seam in
`internal/fuzz` (register an external provider; append its bucketized
counters to the coverage vector), demonstrated via a source overlay
on a pinned Go commit, with controls. Treat it as the evidence base
for an upstream proposal, not as something to deploy: for combined
feedback today, use Arrangement C.

## Choosing

```mermaid
flowchart TD
    Q1{Need the engine to learn\nC-internal state?} -- no --> A[Arrangement A\nnative go test -fuzz]
    Q1 -- yes --> Q2{Need ASan/UBSan\non the C side?}
    Q2 -- yes, and Go harness\nis a thin shim --> B[Arrangement B\nlibFuzzer, C-only coverage]
    Q2 -- no, and Go-side\ndecode logic matters --> Cc[Arrangement C\nlibFuzzer, combined coverage]
```

| | Engine | Sees Go | Sees C | ASan/UBSan | `testing.F` UX | Toolchain |
|---|---|---|---|---|---|---|
| A | `go test -fuzz` | ✓ | ✗ | ✗ | ✓ | released |
| B | libFuzzer | ✗ | ✓ | ✓ | ✗ | released + LLVM |
| C | libFuzzer | ✓ | ✓ | ✗ | ✗ | released + LLVM |
| D | `go test -fuzz` | ✓ | ✓ | ✗ | ✓ | pinned overlay (research) |

Whichever row you pick, the fuzztape layer is identical: the same
tape decode, the same machine, the same oracles, and — because tapes
are just bytes — a crash found under one engine replays under
another harness for the same machine. Start with A because it is
free; move to B or C when the bug you're hunting lives behind C-only
branches; watch D.

## Feature coverage

The full repository-wide `fuzztape v0.6.0` capability map lives in the
[API Reference & Capability Tour](api-reference.md). In `v0.6.0`, two
additional primitives support foreign-language harnesses without a custom Go
overlay:

- `github.com/tmc/fuzztape/extcoverage` (and `fuzztape covgen`) feeds foreign
  8-bit coverage counters into `go test -fuzz` using generated Go counter
  tables.
- `Tape.Remaining()` and `Tape.Advance(n)` hand unread tape bytes directly to
  a C or subprocess consumer and record the consumed span as a `Draw{Kind: "advance"}`.

## Out-of-scope features for synchronous C targets

Certain fuzztape concurrency features (`sched`, `linear`, `Bubble`, and `Stall`)
do not appear in the C examples by design: the C targets showcased here
(`target.c`, `parser.c`, `machine.c`) are intentionally synchronous single-threaded
state machines.

A future showcase arc will address multi-threaded C libraries: driving concurrent C
worker threads through cgo yield points managed by a `fuzztape/sched` scheduler,
asserting linearizability across languages via `fuzztape/linear`.
