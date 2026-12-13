---
title: boundedrecord — Alloc Bounds
description: "Length-prefixed record decoder checked for framing correctness and bounded allocations with fuzztape/budget.Alloc."
---

## Contract

`Read(io.Reader)` consumes a two-byte big-endian length and its payload.
Payloads from 0 through 256 bytes are accepted. An oversized length is
rejected with `errTooLarge` before its payload is allocated or read. An
empty stream ends with `io.EOF`; an incomplete header or body returns
`io.ErrUnexpectedEOF`. Errors wrap these values, the payload is nil on
error, and bytes after a complete record stay unread.

## Model and oracle

`checkDecode` checks `Read`'s contract directly against the raw frame bytes:
valid headers (`n <= 256` with all `n` bytes available) must return the
exact payload slice and consume `2 + n` bytes; oversized headers
(`n > 256`) must return `errTooLarge` with a `nil` payload after consuming
only the 2-byte header; and truncated or erroring streams must fail with a
`nil` payload and the expected `io.EOF`, `io.ErrUnexpectedEOF`, or injected
error.

`budget.Alloc(t, allocPerByte, allocOverhead)` (`maxPayload/4` = 64 bytes
per tape byte plus `maxOps*1024` = 24576 bytes of overhead), registered from
`Init`, fails a sequence whose cumulative allocations exceed that ceiling.
Under `Machine.Run`, the measurement window includes `Read`'s valid payloads,
`fuzztape`'s `Run`-only `choiceLog` and `valueReuse` slices across up to 24
ops, and roughly 20% `-race` instrumentation overhead; the formula leaves ~30–40%
headroom above worst-case 24-op `-race` runs while keeping short-tape
ceilings (~25 KiB) well below a 65535-byte oversized payload. Negative-control
canaries live in `canary_test.go` using `internal/canarytest`.

## Ops

At most 24 ops per tape. Ops with an argument use
`fuzztape.NewRecordedOp`, so `Machine.Exec` records show it:

- `build(n, seed, step)`: replaces the frame with a valid record of
  length `n` in `0..256` whose payload is `seed + i*step`, so every length
  is covered without running the tape dry.
- `mutate(n)` (`When: len(frame) >= 2`): overwrites the length header with
  `n` in `0..65535`.
- `truncate` (`When: len(frame) > 0`): cuts the frame to a strict prefix.
- `append_record(n, seed, step)` (`When: len(frame) <= 512`): appends
  another valid record.
- `decode(reader)`: decodes through `bytes` (`bytes.Reader`), `one-byte`
  (`iotest.OneByteReader`), `data-err` (EOF with the final bytes), or
  `err-after` (an injected error after a tape-chosen cut).

`TestRecordMachine` wraps the ops with `stats.Wrap` and fails if any never
runs.

## Count the harness too

The budget includes the reader and the cost of recording state. Allocating
a lookahead buffer for every decode can exhaust it even for valid records.
The machine already knows how many bytes remain, so `eofReader` returns
EOF with the last bytes directly. The state summary prints the frame
length and error instead of copying the payload into each replay log.

```sh
go test -count=1 -v ./boundedrecord -run '^Test(RepeatedDataEOF|RecordAllocationCanary)$'
```

The first test decodes a valid 256-byte payload 16 times. The canary
checks the opposite case, where a faulty decoder allocates an oversized
payload before rejecting its length. Both tests use the same budget.

## Corpus

The seeds in `testdata/fuzz/FuzzRecord/` are shared by `Machine.Run` and
`FuzzRecord`. `TestRecordReplay` pins each seed's calls, arguments
included, along with two boundary tapes. A decoding change that changes a
seed's meaning fails the test.

| Input | Calls |
|-------|-------|
| `length-order` | `build(0, 0x00, 0x00)`, `mutate(65535)`, `decode(bytes)` |
| `truncation` | `build(1, 0x78, 0x00)`, `decode(bytes)`, `truncate`, `decode(one-byte)` |
| `multi-record` | `build(1, 0x61, 0x01)`, `append_record(1, 0x62, 0x02)`, `decode(one-byte)` |
| `boundary-255` | `build(255, 0x55, 0x03)`, `decode(bytes)` |
| `boundary-256` | `build(256, 0x55, 0x03)`, `decode(one-byte)` |

`TestRecordCorpusAudit` requires zero `corpus.Audit` findings.

## Planted bug

`read(r, true)` checks the length after `make([]byte, n)`. It still
returns `errTooLarge` without reading the payload, so its results match
the reference exactly. Only the allocation differs.

`TestRecordAllocationCanary` asserts on `Machine.Exec` results, not log
text. For each failing input it requires that the ops start with `build`,
`mutate`, `decode`, and that the last `decode` saw one oversized record
and passed `Check`. Any later ops may only be `build`. The failure must
come in the `cleanup` phase, where `budget.Alloc` reports. The fixed
decoder must pass the same input.

- `replay` runs the `length-order` seed (`mutate(65535)`) against the
  mutant.
- `discover` reruns the test binary in `t.TempDir()` with
  `-fuzztape.seed=1`, where `Machine.Run` finds the bug in random inputs,
  shrinks it, and saves it under the child's `testdata/fuzz/FuzzRecord/`.
  The parent requires that this saved seed is the only file written, then
  executes it.

<Accordion title="Historical v0.3.0 notes">

With `-fuzztape.seed=1`, the first random case (353 bytes, 19 ops)
allocates 207448 bytes against a 22032-byte ceiling. It shrinks to 46
bytes:

```text
shrunk to 46 bytes: ["build(0, 0x00, 0x00)" "mutate(16128)" "decode(bytes)" "build(0, 0x00, 0x00)" "build(0, 0x00, 0x00)"]: budget: 46-byte input allocated 17912 bytes, over the 17120-byte ceiling (16/byte + 16384)
```

Under `-race` the same input allocates 18152 bytes. The byte counts in
this README were measured with go1.27.0 on darwin/arm64 and shift with
the toolchain; the tests assert only the comparisons. Two things in this
output come from the shrinker, not from the example:

- The trailing `build` ops remain because fuzztape v0.3.0 removes ops
  before it lowers byte values. Those bytes became zero-length builds
  only after op removal had finished. The first 40 bytes alone still
  fail.
- `mutate(16128)` is the smallest length value bisection reached that
  still breaks the budget. Halving its high byte gives 7936, whose
  8192-byte buffer fits under the ceiling. The margin is about 800 bytes
  (about 1000 under `-race`).

</Accordion>

## Limits of budget.Alloc

`budget.Alloc` measures the process's cumulative allocation once, at the
end of the sequence, against a ceiling of `maxOps*1024` (24576) bytes plus
`maxPayload/4` (64) bytes per tape byte. An oversized length from 257 up to
that ceiling, less about 1 KB of harness allocation, stays under it, so the
machine does not catch the planted bug for those lengths. On an 8-byte
`build`, `mutate(n)`, `decode` tape (`length-order`), the ceiling is 25088
bytes, so `n = 65535` (allocating ~66.4 KB) is over 2.6x above it. A
512-byte tape raises the ceiling to 57344 bytes, which `n = 65535` still
exceeds on a single decode.

`TestReadOversizedAllocation` covers the rest. For lengths 257, 300,
4096, 16384, and 65535 it measures the mean bytes allocated by 1000
rejected reads and requires fewer than `n`. It requires the mutant to
allocate at least `n`, which shows the measurement detects the bug.
Rejected reads allocate about 96 bytes (about 190 under `-race`). The
mutant allocates `n` rounded up to a size class, plus that.

The counter is process-wide, so none of these tests run in parallel, and
`TestMain` sets `GOMAXPROCS(1)` to prevent background runtime thread
allocations from adding noise to `budget.Alloc` measurements. `Read` on a
blocking reader still needs its caller to arrange a deadline.

## Run

From the module root (`fuzztape v0.6.0`):

```sh
go test -race -count=1 ./boundedrecord
go test -count=1 ./boundedrecord -run '^TestRecordAllocationCanary$' -v
go test ./boundedrecord -run '^$' -fuzz '^FuzzRecord$' -fuzztime=5s -parallel=1
```

Measured output on `fuzztape v0.6.0`:

```text
canary_test.go:124: shrunk to 15 bytes: ["build(0, 0x00, 0x00)" "mutate(24577)" "decode(bytes)"]: budget: 15-byte input allocated 28248 bytes, over the 25536-byte ceiling (64/byte + 24576)
```
