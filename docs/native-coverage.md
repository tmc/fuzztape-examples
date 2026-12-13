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
cgo and a C compiler, run the checksum test.

```sh
(cd c-libfuzzer && go test -count=1 -v . -run '^TestParserBugCanary$')
```

The [recorded run](../c-libfuzzer/README.md) includes this line.

```text
--- PASS: TestParserBugCanary (1.23s)
```

The test builds a second parser that skips the checksum check. Fuzztape
shrinks a disagreement with the Go reference to a tape whose last packet
has a bad checksum. The test passes when the faulty parser accepts it and
the correct parser rejects it.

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
