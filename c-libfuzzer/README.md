# Fuzztape + C with libFuzzer

This submodule demonstrates the inverted C-fuzzing arrangement (Arrangement B
in [../docs/fuzzing-c-libraries.md](../docs/fuzzing-c-libraries.md)):
libFuzzer owns the byte-input loop, and Go uses a
[fuzztape](https://github.com/tmc/fuzztape) tape to turn each input into a
short sequence of operations over a C parser.

The important split is intentional. Go's `go test -fuzz` coverage does not
see C branches after a cgo call. Here `c/parser.c` is compiled with Clang
sanitizer coverage instead, so libFuzzer receives native C edge feedback and
AddressSanitizer/UndefinedBehaviorSanitizer reports. The Go code is a
`-buildmode=c-archive` library built with `-tags=libfuzzer_carchive` (so the
archive contains no uninstrumented copy of `c/parser.c`), not the fuzzing
driver.

## Run

	cd c-libfuzzer
	make fuzz

`make fuzz` builds `build/fuzz-parser` and runs 1,000 inputs. The generated
archive, header, and executable stay under `build/` and are ignored by Git.
To keep fuzzing, run the executable directly:

	build/fuzz-parser -max_total_time=60 corpus

The optional `corpus` directory is libFuzzer's corpus and stores raw binary
tape bytes. Do not pass Go fuzz corpus files (`testdata/seeds`, which use the
`go test fuzz v1` ASCII envelope) directly to libFuzzer; extract raw tape
bytes first with `scripts/extract_seeds.go` (which `make mcdc` does
automatically into `build/seeds`).

`make mcdc` measures modified condition/decision coverage of `c/parser.c`
over a corpus (`CORPUS=<dir>`, default `build/seeds` extracted from
`testdata/seeds`). See [EVIDENCE.md](EVIDENCE.md) for what the seeds cover
and what fuzzing adds.

The selected `clang` must include libFuzzer's runtime. Some Apple Xcode
toolchains omit it; if so, install LLVM and use that `clang`. The
Makefile prefers `$(brew --prefix llvm)/bin/clang` when it exists.

If needed, you can also force a specific compiler:

	make CLANG=/path/to/clang fuzz

`make check` always builds the Go archive and syntax-checks the C sources, but
does not link or run libFuzzer. `go test -race ./...` runs the Go-side
`fuzztape.Machine`, op-frequency stats, seed audits, Go/libFuzzer decoding
parity, and the `-DPARSER_BUG` canary against both engines.

## Layout

- `harness.go` exports `FuzzTapeOneInput` and defines `parserMachine` over one
  shared `parserOps` table and `execTape` executor so `go test` and libFuzzer
  decode identical tapes to identical operations and oracle checks. Packet
  generation uses `IntRange`, `Weighted`, and `OneOf` across both small and
  signed-byte/near-255 payloads (`maxBuffer = 260`) and arbitrary flag bits.
- `parser_cgo.go` (`//go:build !libfuzzer_carchive`) compiles `c/parser.c` for
  ordinary `go test` builds while keeping `build/fuzztape.a` free of any
  uninstrumented `_parser_parse` symbol.
- `harness_test.go` exercises `parserMachine.Run`, op starvation tracking via
  `stats.Wrap`, seed auditing (`corpus.Audit` on `testdata/seeds` and
  `testdata/fuzz/FuzzParser`), Go/libFuzzer decoding parity, and the
  `-DPARSER_BUG` canary for both `Machine.Run` and `FuzzTapeOneInput`.
- `c/fuzz_driver.c` provides libFuzzer's required `LLVMFuzzerTestOneInput`
  symbol and calls the Go export.
- `c/parser.c` and `c/parser.h` are the C system under test. It is ordinary
  bounds-checked packet parsing; the compile flags on `c/parser.c` provide the
  coverage and ASan/UBSan checks that guide libFuzzer.
- `scripts/extract_seeds.go` decodes `go test fuzz v1` seed files into raw
  binary tapes for `make mcdc`.

The resulting path is:

	libFuzzer input -> fuzztape.Tape -> cgo call -> sanitizer-instrumented C parser

For combined Go + C coverage under libFuzzer, see
[../combined-libfuzzer](../combined-libfuzzer). For feeding C coverage back
into Go's native `go test -fuzz` engine, see
[../ccoverexample](../ccoverexample). For a comparison of all arrangements,
see [../docs/fuzzing-c-libraries.md](../docs/fuzzing-c-libraries.md).
