# Framed stream retries

This example queues messages with a two-byte big-endian length, flushes them
through an `io.Writer`, and reads frames through an `io.Reader`. The types are
private to the example; `example_test.go` shows the ordinary round trip.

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

The machine has five operations:

- `append` draws up to 65 bytes, including one length that must be rejected.
- `flush` consumes an armed write fault if present, or chooses full progress,
  short progress with or without error, zero progress without error, or full
  progress with error. A later `flush` is the retry.
- `read` consumes an armed read fault if present, or chooses a chunk size of
  1–8 bytes and a fault offset of 0–3 `Read` calls inside `reader.read()`'s
  loop: ordinary reads, zero progress, `(0, err)`, `(n > 0, err)`, or
  `(n > 0, io.EOF)` (including frame completion alongside `io.EOF`).
- `fail_write` (`faults.FailWriteOp`) arms a one-shot write error on
  `faults.ReadWriter` when pending bytes are queued.
- `fail_read` (`faults.FailReadOp`) arms a one-shot read error on
  `faults.ReadWriter`.

`fuzztape/faults.ReadWriter` supplies first-class one-shot read and write error
ops. Its v0.2.0 API does not supply partial byte counts or mid-loop `(n, err)`
faults, so a scripted endpoint supplies those. Fault choices come from the
operation's tape before I/O begins; the number of internal read calls does not
change tape decoding.

The reference independently encodes accepted messages and predicts the
delivered byte count from each requested write. After every operation, the
wire must equal the delivered prefix and the queue must equal the remaining
suffix. Read expectations use the original messages and their boundaries,
independent of the reader's frame parser. The checks also compare read offsets,
retained partial bytes, and slice aliasing (returned messages are mutated after
comparison and checked across later reads).

`TestShortWriteRegression` replays a constructed 36-byte tape: append `"A"`,
write one byte with an error, retry, and decode `"A"`. It checks the operation
trace and progress counts. The textual seed is retained under
`testdata/fuzz/FuzzFramedStream/short-write`.

`TestShortWriteCanary` runs the planted bug (discard the whole queue after a
positive short write) in isolated `t.TempDir()` subprocesses: `replay` verifies
the exact diagnostic and two-operation trace on the retained tape, and
`discover` runs `Machine.Run` with `Name: ""` and a pinned seed to prove
organic discovery and shrinking without writing to the corpus. Normal tests and
fuzzing use the fixed implementation.

Run from the module root:

```sh
go test -count=1 ./framedstream
go test -race -count=1 ./framedstream
go test -count=1 -run '^Test(ShortWrite(Regression|Canary)|FramedStreamCorpusAudit)$' -v ./framedstream
go test -run '^$' -fuzz '^FuzzFramedStream$' -fuzztime=5s -parallel=1 ./framedstream
```

`TestFramedStream` runs 300 `Machine.Run` cases plus the saved corpus, wraps
the ops with `stats.Wrap`, and verifies that every op and key fault branch
(`errPendingFull`, short writes, partial-read errors, complete-frame-with-error,
and multi-`Read` loop faults) executed. Each input executes at most 32
operations.

This is a sequential in-memory example. It does not test concurrent calls,
real sockets, deadlines, reconnects, durability, or a transport that claims
to accept bytes and silently loses them. Fixed behavior is tested under
scripted faults. These tests make no performance or coverage claim.
