# Combined Go and C coverage under libFuzzer, from scratch

This example fuzzes a buggy C state machine from a Go harness with
coverage feedback from **both** languages, using only a released Go
toolchain and an LLVM clang. No modified toolchain, no source overlay.

The planted bug (`c/machine.c`) fires only after the exact transition
sequence 1, 2, 3, 1, 2. Every intermediate state lives in C, so a
fuzzer that cannot see C branches has no signal to retain the
prefixes. Here libFuzzer sees them, and finds the bug in seconds:

	make fuzz

That command "fails": libFuzzer exits non-zero when the harness
panics and writes the crashing input to `build/crash-*`. That failure
is the example succeeding. Replay it with:

	build/fuzz-machine build/crash-<hash>

Or replay the shrunk crash bytes directly in Go via `go test ./...`
(which also runs the `model.Pair` differential test, tape-parity checks,
and both enabled and `-DCOMBINED_DISABLE_REVOKED_COMMIT` negative-control
checks on `testdata/crash-canary`):

	go test -v ./...

## How it works

Three mechanisms, one per build step:

1. **The Go compiler has a libFuzzer mode.** Built with
   `-gcflags=all=-d=libfuzzer`, Go code carries libFuzzer-compatible
   inline 8-bit counters and comparison hooks — the same
   instrumentation `go test -fuzz` uses internally. The hook
   implementations in the runtime are behind the `libfuzzer` build
   tag, so `-tags=libfuzzer` is also required; without it the build
   fails at link with `undefined builtin "runtime.libfuzzerTraceConstCmp8"`.
   Adding `libfuzzer_carchive` excludes `machine_cgo.go` so `build/harness.a`
   contains no uninstrumented copy of `c/machine.c`. `-buildmode=c-archive`
   turns the harness into a C library exporting `LLVMFuzzerTestOneInput`:

		go build -tags=libfuzzer,libfuzzer_carchive \
			-gcflags=all=-d=libfuzzer \
			-buildmode=c-archive -o build/harness.a .

2. **Clang instruments the C the same way.** `-fsanitize=fuzzer`
   compiles `c/machine.c` with the identical counter ABI and links
   libFuzzer's runtime, which supplies `main`:

		clang -O1 -g -fsanitize=fuzzer -Ic c/machine.c build/harness.a \
			-o build/fuzz-machine

3. **At startup each side registers its counters** with the one
   engine via `__sanitizer_cov_8bit_counters_init`. libFuzzer then
   retains any input that makes progress in either language:

		INFO: Loaded 2 modules   (5378 inline 8-bit counters): 21 [...], 5357 [...]

   21 counters are the C machine; the rest are the Go harness and
   runtime. `make verify` asserts this line. The harness also exports
   `LLVMFuzzerInitialize` to force the Go runtime (which bootstraps
   asynchronously in c-archive mode) to finish starting before
   libFuzzer begins; without that barrier the registration races the
   banner, though counters register and guide fuzzing either way.

The harness decodes each input with the same 2-byte-per-step
[fuzztape](https://github.com/tmc/fuzztape) `Machine` op layout as
[../ccoverexample](../ccoverexample) (`IntN(1)` op selector + step input
byte). Tape reads are strictly front-to-back, so libFuzzer's byte-level
minimizer shrinks the decoded operation sequence without knowing it
exists, and crash tapes (`testdata/crash-canary`:
`\x00\x01\x00\x02\x00\x03\x00\x01\x00\x02`) are cross-engine portable
between `combined-libfuzzer` and `ccoverexample` without translation.

## Requirements

- A released Go toolchain (nothing pinned; `-d=libfuzzer` and the
  `libfuzzer` tag are undocumented internals but are what OSS-Fuzz
  builds on).
- A clang whose runtime includes libFuzzer. Apple's Xcode clang
  ships without `libclang_rt.fuzzer_osx.a` and cannot do the final
  link; the Makefile prefers `$(brew --prefix llvm)/bin/clang` and
  accepts `make CLANG=/path/to/clang`.

## Trade-offs

This arrangement gives up the native `go test -fuzz` UX: there is no
`testing.F`, no typed `f.Fuzz` arguments, and no `testdata/fuzz`
corpus management — the entry point is a raw `LLVMFuzzerTestOneInput`
and corpus/crash handling is libFuzzer's. The sibling
[../ccoverexample](../ccoverexample) explores the other direction:
keeping the native Go fuzzer and feeding it C counters, which today
requires overlaying two files of `internal/fuzz` on a pinned toolchain.
See [../docs/fuzzing-c-libraries.md](../docs/fuzzing-c-libraries.md)
for how the arrangements compare.
