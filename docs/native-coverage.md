---
title: See inside a C parser
description: Use a Go test to check packet checksums and C coverage to guide the search for new cases.
---

Four hand-written inputs reached 81% of the branches in a C packet parser.
Yet they showed that only **one of four conditions** could independently
change a decision. Which cases did the tests miss?

Take the checksum rule. Version 2 gives bytes from `0xa0` through `0xaf`
special treatment. To show that both parts matter, keep the byte fixed and
change the version, then keep version 2 fixed and change the byte.

| Version | Byte | Special treatment |
| --- | --- | --- |
| 2 | `0xa5` | Yes |
| 1 | `0xa5` | No |
| 2 | `0xb5` | No |

The first two rows isolate the version check. The first and last isolate
the byte check. This is what modified condition/decision coverage (MC/DC)
measures.

## Check the answer in Go

From the [examples root](quickstart.md#use-the-examples-checkout) with
cgo and a C compiler, run the checksum test. The `c-libfuzzer` module
uses Fuzztape v0.4.0.

```sh
(cd c-libfuzzer && go test -count=1 -v . -run '^TestParserBugCanary$')
```

The test builds a second parser that skips the checksum check. The
`seed1` subtest requires the search to shrink to a single operation,
`parse_corrupt(4601000001)`. Read the argument as five hex bytes.

```text
46      01       00       00      01
magic   version  length   flags   checksum
```

Length zero means there are no payload bytes to add. The checksum should
be `00`, but the packet carries `01`. Even this empty packet distinguishes
the parsers.

To see the disagreement directly, replay the [two-byte seed](../c-libfuzzer/README.md#seeds)
against the faulty build from inside `c-libfuzzer`.

```sh
CGO_CFLAGS=-DPARSER_BUG PARSER_BUG_CANARY=replay PARSER_BUG_TAPE=0201 \
  PARSER_BUG_MINIMAL=1 go test -count=1 -v . -run '^TestParserBugCanary$'
```

The diagnostic shows both the tape and the packet it generates.

```text
0201: [parse_corrupt(4601000001)]: parser_parse(4601000001) = 1, reference says 0
```

The faulty C parser accepts the packet (`1`). The Go reference rejects
it (`0`). The [full test](../c-libfuzzer/README.md#the-planted-bug)
also checks that the correct C parser agrees with Go. Different tapes
can generate this same packet, so compare decoded operations when
reading the shrink log.

## Let C guide the search

The Go test establishes that the check catches a mistake. To explore more
paths through C, the example gives libFuzzer the same Fuzztape decoder
through `Machine.Exec`. Only the C parser supplies coverage feedback.
That lets libFuzzer keep an input for taking a new path inside the parser
even when the Go calls look identical.

In [four recorded runs](../c-libfuzzer/EVIDENCE.md), adding 25 seconds
of fuzzing brought MC/DC from one condition to all four. Three runs still
missed a branch that rejects a forbidden zero byte. The measurement covers
this parser with Fuzztape v0.3.0 and Clang 22.1.8. Results vary by run.

For feedback from both languages, see [combined Go and C counters](../combined-libfuzzer/README.md).
To keep `go test -fuzz` as the engine, see the
[native coverage guide](fuzzing-c-libraries.md). The
[Swift prototype](../swiftcoverexample/README.md) requires a pinned Go
overlay for live feedback and measures source regions separately.
