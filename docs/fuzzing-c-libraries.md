# Testing C libraries from Go with fuzztape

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

## The tape: bytes in, operation sequences out

A `fuzztape.Tape` reads a flat fuzz input as a sequence of typed
decisions — bytes, bools, bounded ints, choices. Reads are strictly
front-to-back and reads past the end return zero values, so *every*
input decodes to a valid operation sequence, and truncating the input
truncates the behavior:

```
fuzz input:   [ 02 | 1f | 00 | 03 | 01 | 9a ...............]
                │    │    │    │    │    │
tape reads:   IntN(4)=2  IntN(4)=0  IntN(4)=1
                   Byte()=0x1f  Byte()=0x03  Bytes(n)=...
                │         │         │
decoded ops:  parse(buf)  reset     append(0x03, ...)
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

```go
type pair = model.Pair[*sutState, *refModel]

var machine = fuzztape.Machine[pair]{
	Name: "FuzzMachine",
	Init: model.Init(
		func(t *fuzztape.T) *sutState {
			ccover.ResetMachine()
			return new(sutState)
		},
		func(t *fuzztape.T) *refModel {
			return newRefModel()
		},
	),
	Ops: []fuzztape.Op[pair]{
		model.Op("step", func(t *fuzztape.Tape) byte { return t.Byte() },
			(*sutState).step, // cgo call into the C library
			(*refModel).step, // pure Go reference model
		),
	},
	Check: func(t *fuzztape.T, p pair) {
		if canaryEnabled && ccover.RevokedCommit() { // C-side oracle (CCOVER_CANARY=1)
			t.Fatalf("C target committed a privileged write after revocation")
		}
	},
	MaxOps: 8,
}

func FuzzMachine(f *testing.F) {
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

Worked example: `ccoverexample/machine_test.go` — including a planted
C-only bug (gated behind `CCOVER_CANARY=1` so default `go test -fuzz`
stays green) that this arrangement demonstrably struggles to find,
which is the control for the others.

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

Worked example: `c-libfuzzer/` (a bounds-checked packet parser;
`make fuzz`).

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
register with the one engine at startup:

	INFO: Loaded 2 modules (5378 inline 8-bit counters): 21 [...], 5357 [...]

Now progress in *either* language is retained: the tape decode
branches, the harness logic, and every C state transition all guide
the same corpus. The harness exports both `LLVMFuzzerInitialize` (so
the async c-archive Go runtime finishes registering its counters before
libFuzzer starts) and `LLVMFuzzerTestOneInput` directly from Go, using
the same 2-byte-per-step op-selector layout as `fuzztape.Machine` so
crash tapes replay across both engines without translation:

```go
//export LLVMFuzzerInitialize
func LLVMFuzzerInitialize(argc *C.int, argv ***C.char) C.int { return 0 }

//export LLVMFuzzerTestOneInput
func LLVMFuzzerTestOneInput(data *C.uint8_t, size C.size_t) C.int {
	var input []byte
	if size > 0 {
		input = unsafe.Slice((*byte)(unsafe.Pointer(data)), int(size))
	}
	replayTape(input)
	return 0
}

func replayTape(input []byte) {
	t := fuzztape.New(input)
	C.machine_reset()
	for range maxOps {
		if t.Done() {
			break
		}
		_ = t.IntN(len(combinedMachine.Ops)) // matches Machine op-selector layout
		C.machine_step(C.uint8_t(t.Byte()))
		if C.machine_revoked_commit() != 0 {
			panic("C machine committed a privileged write after revocation")
		}
	}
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

Worked example: `combined-libfuzzer/` — its README is the
from-scratch walkthrough of the three build mechanisms.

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

How fuzztape's packages map across the repository:

| Feature | Exercised by | Role |
|---|---|---|
| `Tape` (`Byte`, `IntN`, `Bytes`, `Done`) | all examples | Sequential front-to-back input decoding |
| `Machine` (`Init`, `Ops`, `Check`, `MaxOps`) | all Go, C, and Swift examples | Stateful property-test harness |
| `Machine.Run` shared corpus | all Go examples, `ccoverexample`, `c-libfuzzer`, `combined-libfuzzer`, `swiftcoverexample` | Bounded pseudo-random execution in plain `go test` |
| `Gen` (`IntRange`, `Map`, `Const`, `StringASCII`, `Weighted`, `OneOf`, `Pick`, `Duration`) | `walstore`, `cachedstore`, `boundedrecord`, `transferledger`, `ttlcache` (`Duration`, `Pick`), `ccoverexample` (`OneOf`, `Weighted`), `c-libfuzzer` (`OneOf`, `Weighted`, `IntRange`), `swiftcoverexample` (`OneOf`, `Pick`) | Structured packet, timing, and key-value generators |
| `Op` combinators (`When`, `Weight`, `OpOver`, `NewOp`) | `walstore` (`OpOver`, `NewOp`), `leasepool` (`OpOver`), `ccoverexample` (`OpOver`), `cachedstore`, `walreset`, `c-libfuzzer`, all 6 Go pattern packages | Guarded, weighted, and rejection-free collection operations |
| `model` (`Pair`, `Init`, `Op`, `Equal`, `EqualFunc`) | `walstore`, `transferledger`, `ccoverexample`, `combined-libfuzzer`, `swiftcoverexample` | Differential testing against reference models |
| `budget` (`Ledger`, `Alloc`) | `walstore` (`Alloc`), `boundedrecord` (`Alloc`), `leasepool` (`Ledger`), `ccoverexample` (`Ledger`, `Alloc`) | Leaked handle tracking and allocation ceilings |
| `faults` (`ReadWriter`, `FailWriteOp`, `FailReadOp`) | `walstore`, `framedstream` | Tape-driven I/O fault injection |
| `corpus` (`Add`, `Audit`, `Seeds`, `ReadFile`) | `walstore`, `cachedstore`, `walreset`, all 6 Go pattern packages, `c-libfuzzer` (`Add`, `Audit`, `ReadFile`) | Seed vector ingestion, parsing, and dead-seed detection |
| `stats` (`Wrap`, `Report`) | `walstore`, `cachedstore`, `walreset`, all 6 Go pattern packages, `c-libfuzzer` | Op execution counting and starvation assertion |
| `trace` (`Repro`, `File`, `Write`) | `walstore`, `ccoverexample` | Automatic generation of paste-able regression tests |
| `splice` (`Splits`, `Cross`) | `walstore` | Crossing corpus tapes at operation boundaries |
| `sched` (`Scheduler`, `StepOp`, `SettleOp`) & `Bubble` / `Stall` | `walreset` (`sched`, `Bubble`, `Stall`), `cachedstore` (`sched`, `SettleOp`, `Bubble`, `Stall`), `workqueue` (`sched`, `SettleOp`, `Bubble`), `walstore` (`Bubble`) | Deterministic concurrency scheduling, stall timeouts, and goroutine leak detection |
| `linear` (`History`, `Check`, `Assert`) | `cachedstore`, `workqueue` | Linearizability checking over concurrent histories |

## Out-of-scope features for synchronous C targets

Certain fuzztape concurrency features (`sched`, `linear`, `Bubble`, and `Stall`)
do not appear in the C examples by design: the C targets showcased here
(`target.c`, `parser.c`, `machine.c`) are intentionally synchronous single-threaded
state machines.

A future showcase arc will address multi-threaded C libraries: driving concurrent C
worker threads through cgo yield points managed by a `fuzztape/sched` scheduler,
asserting linearizability across languages via `fuzztape/linear`.
