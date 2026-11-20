# Bounded records

`Read(io.Reader)` consumes a two-byte big-endian length and its payload.
Payloads from 0 through 256 bytes are accepted. The length check precedes
allocation; oversized records stop after the header. An empty stream ends
with `io.EOF`, while incomplete headers or bodies return
`io.ErrUnexpectedEOF`. Errors wrap these values. Trailing bytes belong to
the next record and remain unread.

The fuzztape machine runs at most 24 operations per tape:

- `build`: replaces the frame with a valid record whose length is drawn from
  `fuzztape.IntRange(0, 256)` and whose payload is synthesized from a 2-byte
  pattern (`seed + i*step`), avoiding tape exhaustion on large payloads while
  covering every length in `0..256`.
- `mutate` (`When: len(frame) >= 2`): overwrites the frame's two-byte length
  header with a value drawn from `fuzztape.IntRange(0, 65535)`.
- `truncate` (`When: len(frame) > 0`): shortens the frame to a strict prefix.
- `append_record` (`When: len(frame) <= 512`): appends another valid record
  to exercise multi-record streams.
- `decode`: reads consecutive records from the frame through a tape-selected
  reader (`bytes.NewReader`, `iotest.OneByteReader`, `iotest.DataErrReader`,
  or a mid-stream injected-error reader) and compares every record's payload,
  error class, and byte consumption against an independent byte-slice
  reference parser (`referenceAt`).

`TestRecordMachine` wraps the ops with `stats.Wrap` and asserts that every op
is exercised. All regression seeds (`length-order`, `truncation`,
`multi-record`) live in `testdata/fuzz/FuzzRecord/` and are audited by
`TestRecordCorpusAudit` using `corpus.Audit`.

`budget.Alloc(t, 16, 16384)` checks cumulative process allocation at the end
of each sequence. It detects an allocation bug after it happens; the
decoder's length check prevents it. The planted variant (`lateCheck`) moves
the 256-byte check after `make`. Its two-byte wire length still bounds each
requested payload buffer to 65535 bytes, and the 16384-byte overhead leaves
headroom for harness allocations and `-race` shadow state. As a result, a
single oversized decode whose length lies below the per-tape ceiling
(`16384 + 16*len(tape)`, roughly 16–24 KB on random tapes) stays under budget
and is not caught individually, whereas larger oversized lengths (including
`32768` and `65535`) trip the ceiling immediately.

`TestRecordAllocationCanary` runs two child-process checks in `t.TempDir()`:

- `replay` loads `testdata/fuzz/FuzzRecord/length-order` via `corpus.ReadFile`
  and replays it against the mutant, requiring the `budget:` diagnostic and
  the `build`/`mutate`/`decode` sequence with no semantic oracle mismatch.
- `discover` runs `Machine.Run` organically (`m.Name = ""`, pinned
  `-fuzztape.seed`) against the mutant, requiring that it discovers and
  shrinks the bug to `build`, `mutate`, `decode` and leaves zero files in
  the temp directory.

Run from the module root:

```sh
go test -race -count=1 ./boundedrecord
go test -count=1 ./boundedrecord -run '^TestRecordAllocationCanary$' -v
go test ./boundedrecord -run '^$' -fuzz '^FuzzRecord$' -fuzztime=5s -parallel=1
```

The allocation counter measures the whole test process; these tests do not
run in parallel. A blocking reader still requires its caller to arrange a
deadline.
