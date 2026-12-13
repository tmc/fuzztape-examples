---
title: Check a C packet parser
description: "The C parser and Go reference must agree when only a checksum changes."
---

The C parser and Go reference must agree when only a checksum changes. The `c-libfuzzer` test uses `Machine.Exec`.

## Run the test

From the [examples root](../docs/quickstart.md#use-the-examples-checkout) with cgo and a C compiler, run the following command.

```sh
(cd c-libfuzzer && go test -count=1 -v . -run '^TestParserBugCanary$')
```

Output excerpt from Go 1.26.3 on macOS arm64.

```text
--- PASS: TestParserBugCanary (1.23s)
```

The Go test checks the decoder and oracle. The separate Clang build supplies native counters.

## Contract

`c/parser.c`'s header comment specifies the packet format:

```text
magic 'F' | version 1 or 2 | payload length | flags | payload | checksum
```

`parser_parse` returns 0 for a malformed packet, and otherwise 2 if flag
bit 1 is set and 1 if not. A packet is malformed if it is short, has the
wrong magic or version, has a length that disagrees with its size, has a
payload byte its flags forbid (0 with flag bit 0 set, 0xff without), or
has a wrong checksum. The checksum is the payload's byte sum, with each
version-2 payload byte of the form 0xaN also xoring in 0x5a.

## Oracle

`reference` in `harness.go` is a second decoder written from that
specification, not transcribed from the C. Every parse is checked against
it, which is what lets the harness notice a rejection that has gone
missing: a generator only produces inputs it believes are valid, so it
cannot tell that a bad packet should have been rejected. Generated valid
packets are also checked against the result the generator expects.

## Operations

`parserMachine` is the only decoder. `go test` runs it through
`Machine.Run` and `Machine.Fuzz`; libFuzzer runs it through
`FuzzTapeOneInput`, which calls `Machine.Exec` and panics on a failure,
since a crash is what libFuzzer records. A tape therefore names the same
op sequence under either engine.

| op | draws | checks |
| --- | --- | --- |
| `reset` | nothing | clears the buffer |
| `append_raw` | up to 32 raw bytes | appends to the buffer (capped at 260, the largest packet) |
| `parse_buffered` | nothing; enabled only when the buffer is non-empty | parses the buffer |
| `parse_packet` | a valid packet | parses it; result must match the reference and the flags |
| `parse_corrupt` | a valid packet and one field to break | parses it; result must match the reference |

`append_raw`, `parse_packet` and `parse_corrupt` are built with
`fuzztape.NewRecordedOp`, so `Machine.Exec` records the bytes each one
used. That is what the tests below assert on.

`parse_corrupt` draws which field to break (magic, checksum, version,
length, or a forbidden payload byte) before it draws the packet. Shrinking
mostly shortens the payload; a choice drawn after the payload would be
read from different bytes every time the payload shrank, and the shrinker
would keep turning one corruption into another.

## Seeds

`testdata/seeds` holds four hand-written tapes. A seed is a tape, not a
packet: each byte is an op selector or a generator draw, so it means
something only under one op table and one version of fuzztape's decoding.
`TestSeeds` pins what each decodes to:

| seed | decodes to |
| --- | --- |
| `packets` | `parse_packet(460101006868)`, `parse_packet(46020103a5ff)` |
| `corrupt-checksum` | `parse_corrupt(4601000001)` |
| `corrupt-payload-magic` | `parse_corrupt(46010100ffff)`, `parse_corrupt(6601000000)` |
| `append-then-parse` | `append_raw(4601000000)`, `parse_buffered()` |

`TestAuditSeeds` runs `corpus.Audit` over the seeds;
because Audit compares op names and not recorded arguments, two seeds
must differ in their op sequence, not just in their packets.

## The planted bug

Building with `-DPARSER_BUG` drops the checksum test from `c/parser.c`.
`TestParserBugCanary` rebuilds the test binary that way and requires:

- `Machine.Run` finds the bug from random tapes, with no seeds and no
  corpus writes, and shrinks it;
- replayed with `Machine.Exec` against the buggy parser, the shrunk tape
  fails in the apply phase of its last op, a `parse_corrupt` of a packet
  whose only defect is its checksum, and `FuzzTapeOneInput` panics with
  the same message;
- the same tape passes against the correct parser.

## Run

```sh
make check    # build the Go archive, syntax-check the C
make fuzz     # build build/fuzz-parser and run 1,000 inputs
make canary   # -DPARSER_BUG under libFuzzer: must crash
make mcdc     # MC/DC coverage of c/parser.c over the seeds
go test -race ./...
```

`make check` does not need libFuzzer's runtime. The others need a clang
that includes it; some Apple Xcode toolchains omit it. The Makefile
prefers `$(brew --prefix llvm)/bin/clang` and accepts
`make CLANG=/path/to/clang`. Everything they produce stays under `build/`,
which Git ignores. To keep fuzzing:

```sh
mkdir -p build/corpus
build/fuzz-parser -max_total_time=60 build/corpus
```

libFuzzer corpus files are raw tape bytes. Do not pass `testdata/seeds`
(`go test fuzz v1` text files) to libFuzzer directly; `make mcdc`
extracts them into `build/seeds` with `scripts/extract_seeds.go`. See
[EVIDENCE.md](EVIDENCE.md) for what the seeds cover and what fuzzing
adds.

## Limits

- Only `c/parser.c` is instrumented. The Go harness, fuzztape, and the
  reference contribute no coverage signal; for that, see
  [../combined-libfuzzer](../combined-libfuzzer/README.md).
- The oracle is only as good as `reference`. A bug that the C and the
  reference share — a misreading of the specification — is invisible.
- `go test` without `-fuzz` runs a few hundred random tapes per `Run`
  (200 in `TestParserMachine` and the canary, 500 in
  `TestStatsOpFrequency`). The canary aims a generator at its planted
  defect. That result is not evidence that unguided random tapes replace
  native coverage.

[Next, combine Go and C counters](../combined-libfuzzer/README.md)
