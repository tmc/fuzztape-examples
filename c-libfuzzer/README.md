---
title: c-libfuzzer — C + ASan
description: Drive a C packet parser from a Go fuzztape Machine under libFuzzer with Clang sanitizer coverage, ASan, and UBSan (Arrangement B).
---

| Tier | OS | Toolchain | ASan/UBSan | Bare `go test`? |
| --- | --- | --- | --- | --- |
| Practical (Arrangement B) | macOS / Linux | Stock Go (`go1.27.0`) + LLVM `clang` (libFuzzer runtime for `make fuzz`/`canary`/`mcdc`) | Yes (`-fsanitize=fuzzer,address,undefined`) | Yes (`go test -race ./...`) |

This module demonstrates the inverted C-fuzzing arrangement (Arrangement B
in [../docs/fuzzing-c-libraries.md](../docs/fuzzing-c-libraries.md)):
libFuzzer owns the byte-input loop, and Go uses a
[fuzztape](https://github.com/tmc/fuzztape) `Machine` to turn each input
into a short sequence of operations over a C packet parser.

Go's `go test -fuzz` coverage does not see C branches after a cgo call.
Here `c/parser.c` is compiled with Clang sanitizer coverage instead, so
libFuzzer gets native C edge feedback and AddressSanitizer/UBSan reports.
The Go code is a `-buildmode=c-archive` library built with
`-tags=libfuzzer_carchive` (so the archive contains no uninstrumented copy
of `c/parser.c`); it is not instrumented itself.

```text
libFuzzer input -> parserMachine.Exec -> cgo call -> instrumented C parser
```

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

They replace three seeds that claimed nothing and tested little: they
decoded to one `parse_packet`, one `append_raw` and a `reset` plus
`parse_packet`, so none reached `parse_corrupt` or `parse_buffered`; and
the one that looked like `append "hello"` read its `05` through `IntN`'s
uniform case, so it appended something else. The rewrite was also
needed because `parse_corrupt` now draws its field first, which changes
what any tape reaching it decodes to. (fuzztape v0.3.0 did not change
how these tapes decode: its `IntN` case-3 change only fixes overflow for
bounds above MaxInt/2.)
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

A real run, reproduced with:

```sh
mkdir -p build
CGO_CFLAGS=-DPARSER_BUG go test -c -o build/parser_bug.test .
PARSER_BUG_CANARY=run build/parser_bug.test \
	-test.run='^TestParserBugCanary$' -fuzztape.seed=1
```

<Accordion title="Historical v0.3.0 notes">

Historical `fuzztape v0.3.0` output:

```text
--- FAIL: TestParserBugCanary (0.00s)
    machine.go:193: fuzztape: seed 1 (rerun with -fuzztape.seed=1)
    --- FAIL: TestParserBugCanary/case0003 (0.00s)
        harness.go:95: parser_parse(46020303e7aa09d5) = 2, reference says 0
        machine.go:302: fuzztape: op sequence (1 ops):
                parse_corrupt
    machine.go:210: fuzztape: shrunk failing input to 10 bytes: 055b0000000000000001
```

</Accordion>

`fuzztape v0.4.0` (`go1.27.0`) output for the same command:

```text
--- FAIL: TestParserBugCanary (0.00s)
    machine.go:238: fuzztape: seed 1 (rerun with -fuzztape.seed=1)
    --- FAIL: TestParserBugCanary/case0003 (0.00s)
        harness.go:95: parser_parse(46020303e7aa09d5) = 2, reference says 0
        machine.go:352: fuzztape: op sequence (1 ops):
                parse_corrupt
    machine.go:255: fuzztape: shrunk failing input to 10 bytes: 055b0000000000000001
```

Run found a version-2 packet with flags 3 and a three-byte payload; the
shrunk tape decodes to `parse_corrupt(4601000001)`, an empty v1 packet
with checksum 1 instead of 0. That is the minimal sequence, the same as
seed `corrupt-checksum`, whose tape is the 2 bytes `0201`. The shrunk tape
is 10 bytes because its selector `05` takes `IntN`'s uniform case and
reads eight more bytes, which value bisection cannot collapse.

Run does not always reach the minimal sequence. Over Run seeds 1–30,
replaying each shrunk tape in the `-DPARSER_BUG` binary, 23 decoded to
`[parse_corrupt(4601000001)]` and 7 kept one or two extra `reset`,
`append_raw` or `parse_corrupt` ops before it. Part of that is the
`When` on `parse_buffered`: deleting an `append_raw` empties the buffer,
disables `parse_buffered`, and changes what every later selector byte
means. Without the `When`, 28 of 30 reach the minimal sequence. So the
canary checks the shape above for a fresh random seed, and separately
pins `-fuzztape.seed=1`, the run quoted here, and requires exactly
`[parse_corrupt(4601000001)]`.

`make canary` checks the same bug under libFuzzer itself: it builds
`build/fuzz-parser-bug` with `-DPARSER_BUG` and requires a crash within
60 seconds. libFuzzer finds it in under a second; in five runs the last status
line before the crash was between `#12` and `#814`:

```text
panic: parser_parse(4601000001) = 1, reference says 0
```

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
  `TestStatsOpFrequency`). That finds the planted bug because
  `parse_corrupt` aims at it, not because random tapes are a substitute
  for coverage-guided fuzzing.

For feeding C coverage back into Go's native `go test -fuzz` engine, see
[../ccoverexample](../ccoverexample/README.md). For a comparison of all
arrangements, see [../docs/fuzzing-c-libraries.md](../docs/fuzzing-c-libraries.md).
