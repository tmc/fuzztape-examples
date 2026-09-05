# Fuzztape + C with libFuzzer

This submodule demonstrates the inverted C-fuzzing arrangement:
libFuzzer owns the byte-input loop, and Go uses a
[fuzztape](https://github.com/tmc/fuzztape) tape to turn each input into a
short sequence of operations over a C parser.

The important split is intentional. Go's `go test -fuzz` coverage does not
see C branches after a Cgo call. Here `c/parser.c` is compiled with Clang
sanitizer coverage instead, so libFuzzer receives native C edge feedback and
AddressSanitizer/UndefinedBehaviorSanitizer reports. The Go code is a
`-buildmode=c-archive` library, not the fuzzing driver.

## Run

	cd c-libfuzzer
	make fuzz

`make fuzz` builds `build/fuzz-parser` and runs 1,000 inputs. The generated
archive, header, and executable stay under `build/` and are ignored by Git.
To keep fuzzing, run the executable directly:

	build/fuzz-parser -max_total_time=60 corpus

The optional `corpus` directory is libFuzzer's corpus. Do not put Go fuzz
corpus files there: the bytes are fuzztape decisions, not direct packet
encodings.

`make mcdc` measures modified condition/decision coverage of `parser.c`
over a corpus (`CORPUS=<dir>`, default `testdata/seeds`). See
[EVIDENCE.md](EVIDENCE.md) for what the seeds cover and what fuzzing
adds.

The selected `clang` must include libFuzzer's runtime. Some Apple Xcode
toolchains omit it; if so, install LLVM and use that `clang`. The
Makefile prefers `$(brew --prefix llvm)/bin/clang` when it exists.

If needed, you can also force a specific compiler:

	make CLANG=/path/to/clang fuzz

`make check` always builds the Go archive and syntax-checks the C sources, but
does not link or run libFuzzer.

## Layout

- `harness.go` exports `FuzzTapeOneInput` and defines `parserMachine`. It uses
  `fuzztape.NewOp` with structured packet generation (`genPacket` with `IntRange`,
  `Weighted`, and payload shaping), `When`-gated operations (`parse_buffered`),
  raw appends, and buffer resets.
- `harness_test.go` exercises `parserMachine.Run`, op starvation tracking via
  `stats.Wrap`, and seed auditing with `corpus.Add` and `corpus.Audit`.
- `c/fuzz_driver.c` provides libFuzzer's required `LLVMFuzzerTestOneInput` symbol
  and calls the Go export.
- `parser.c` is the C system under test. It is ordinary bounds-checked packet
  parsing; the compile flags on this file provide the coverage that guides libFuzzer.

The resulting path is:

	libFuzzer input -> fuzztape.Tape -> Cgo call -> sanitizer-instrumented C parser

This is a demo of the architecture, not a way to make Go's native fuzzer
observe C coverage. For that different goal, the C coverage counters must be
explicitly proxied into instrumented Go branches.
