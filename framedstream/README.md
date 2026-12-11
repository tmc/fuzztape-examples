---
title: framedstream — Partial I/O
description: "Length-prefixed stream framing tested with fuzztape/faults short-write injection, scripted I/O errors, and typed packet generators."
---

This example queues messages with a two-byte big-endian length, flushes them
through an `io.Writer`, and reads frames through an `io.Reader`. The types are
private to the example; `example_test.go` shows the ordinary round trip.

## Contract

An append copies its input. Messages larger than 64 bytes or appends that would
exceed the writer's pending byte limit (default 1,024; set to 160 in the
stateful machine so `errPendingFull` is reachable within `Machine.Run`'s
511-byte tape budget) fail without changing the queue. Each flush makes at most
one write and consumes the returned `n`, even when an error accompanies it. The
next flush retries exactly the unwritten suffix. A short write with a nil error
becomes `io.ErrShortWrite`; `(0, nil)` becomes `io.ErrNoProgress`. An empty
flush succeeds without calling the endpoint.

The reader retains partial frames across errors and never reads beyond the
current frame. EOF inside a frame becomes `io.ErrUnexpectedEOF`. A non-nil
message is complete, including an empty message, and must be consumed even
when the final read also returns an error. Oversized frame headers are
terminal errors. Invalid I/O counts are rejected before indexing buffers;
the example cannot recover the actual progress of a misbehaving endpoint.

## Ops

The machine has five operations:

- `append` draws up to 65 bytes, including one length that must be rejected.
  It is a `fuzztape.NewRecordedOp`, so `Machine.Exec` reports the message,
  as in `append("A")`.
- `flush` consumes an armed `fail_write` error if present. Otherwise it draws
  a limit of 0–66 bytes and one of three outcomes for its single `Write`:
  the whole queue; a partial write injected with
  `faults.ReadWriter.ShortWrite` that returns `io.ErrClosedPipe` or
  `io.ErrShortWrite` (a limit past the queue makes it a whole write with a
  trailing error); or an endpoint that accepts the limit and returns a nil
  error, which breaks the `io.Writer` contract and covers `(0, nil)`. A
  later `flush` is the retry.
- `read` consumes an armed `fail_read` error if present, or chooses a chunk
  size of 1–8 bytes and a fault offset of 0–3 `Read` calls inside
  `reader.read()`'s loop: ordinary reads, zero progress, `(0, err)`,
  `(n > 0, err)`, or `(n > 0, io.EOF)` (including frame completion alongside
  `io.EOF`).
- `fail_write` (`faults.FailWriteOp`) arms a one-shot write error on
  `faults.ReadWriter` when pending bytes are queued.
- `fail_read` (`faults.FailReadOp`) arms a one-shot read error on
  `faults.ReadWriter`.

`fuzztape/faults.ReadWriter` supplies every fault that keeps the `io.Writer`
contract: one-shot errors, and since v0.3.0 short writes that put a prefix
on the wire and return an error. It cannot return a short count with a nil
error, since `ShortWrite` turns that into `io.ErrShortWrite`, and its reads
can fail only with `(0, err)` on the next call. A scripted endpoint under
`faults.ReadWriter` supplies those cases: `(n, nil)` writes and the mid-loop
read faults. Fault choices come from the operation's tape before I/O begins;
the number of internal read calls does not change tape decoding.

## Model and oracle

The reference independently encodes accepted messages and predicts the
delivered byte count from each requested write. After every operation, the
wire must equal the delivered prefix and the queue must equal the remaining
suffix. Read expectations use the original messages and their boundaries,
independent of the reader's frame parser. The checks also compare read offsets,
retained partial bytes, and slice aliasing (returned messages are mutated after
comparison and checked across later reads). Failure messages name the last
operation and the outcome it drew, such as
`flush(short_write 1, io: read/write on closed pipe)`.

## Corpus and regression

`TestShortWriteRegression` runs a constructed 38-byte tape with
`Machine.Exec`: `append("A")`, a flush that `ShortWrite` tears after one
header byte with `io.ErrClosedPipe`, a flush that retries the 2-byte suffix,
and a read that decodes `"A"`. It checks the calls, the progress counts, the
wire, and that `Machine.Splits` ends at the end of the input, so no
operation decoded from zeros past the end. The tape is retained as
`testdata/fuzz/FuzzFramedStream/short-write`; the test requires the file and
the commented `shortWriteTape` literal to match. It replaces the v0.2.0 tape,
whose short write came from the scripted endpoint. To change it, edit the
literal and write the file in Go's corpus format,
`"go test fuzz v1\n[]byte(%q)\n"`.

## Planted bug

`TestShortWriteCanary` runs the planted bug (discard the whole queue after a
positive short write) two ways. `replay` executes the seed with
`Machine.Exec` and requires `append("A"), flush` with this failure in the
`Check` phase:

```text
byte conservation violated after flush(short_write 1, io: read/write on closed pipe): wire=00 pending=, want wire=00 pending=0141
```

`discover` runs `Machine.Run` in a subprocess in an empty `t.TempDir()`,
with `Name: ""` so nothing is saved, and `-fuzztape.seed=1`. It takes the
shrunk input from the child's log, runs it again with `Machine.Exec` in the
parent, and requires an `append, flush` sequence whose flush fails either its
error check or byte conservation, and that the child wrote no files.

<Accordion title="Historical v0.3.0 notes">

With fuzztape v0.3.0 the parent logs:

```text
mutant discovered and shrunk to 102 bytes:
	append("\x00\x00\x00\x00\x00\x00\x00\x00"... (64 bytes))
	flush
apply after op 1: flush error after flush(endpoint 17, nil): got <nil>, want short write
```

The endpoint accepted 17 of 66 bytes with a nil error. The mutant then
dropped the rest and reported success. For seed 1, shrinking did not reduce the message
below 64 bytes. The child's `op sequence` log shows the unshrunk input, so the
parent's `Exec` output is the one to read. Normal tests and fuzzing use the
fixed implementation.

</Accordion>

## Run

Run from the module root (`fuzztape v0.4.0`):

```sh
go test -count=1 ./framedstream
go test -race -count=1 ./framedstream
go test -count=1 -run '^Test(ShortWrite(Regression|Canary)|FramedStreamCorpusAudit|PacketBatchRoundTrip)$' -v ./framedstream
go test -run '^$' -fuzz '^FuzzFramedStream$' -fuzztime=5s -parallel=1 ./framedstream
```

`packet_test.go` (`TestPacketBatchRoundTrip`) also demonstrates pure-Go
`fuzztape.OneOf` and `fuzztape.SliceOf` generator combinators by building
typed packet batches (ping, ASCII text, binary) and verifying round-trip
framing across injected short writes. Canary tests live in `canary_test.go`
using `internal/canarytest`.

Measured output on `fuzztape v0.4.0`:

```text
canary_test.go:99: mutant discovered and shrunk to 102 bytes:
	append("\x00\x00\x00\x00\x00\x00\x00\x00"... (64 bytes))
	flush
--- PASS: TestPacketBatchRoundTrip (0.00s)
```

`TestFramedStream` runs 1,000 `Machine.Run` cases plus the saved corpus, wraps
the ops with `stats.Wrap`, and verifies that every op and key fault branch
(`errPendingFull`, short writes, whole writes with a trailing error,
partial-read errors, complete-frame-with-error, and multi-`Read` loop faults)
executed. `TestFaultShortWriteRetry` checks flush and retry under each
`faults.ReadWriter.ShortWrite` shape directly. Each input executes at most 32
operations.

## Limits

This is a sequential in-memory example. It does not test concurrent calls,
real sockets, deadlines, reconnects, durability, or a transport that claims
to accept bytes and silently loses them. Fixed behavior is tested under
scripted faults. These tests make no performance or coverage claim.
