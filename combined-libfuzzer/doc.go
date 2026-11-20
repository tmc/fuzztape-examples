// Fuzztape-combined-libfuzzer fuzzes a C state machine under libFuzzer with
// coverage feedback from both sides of the cgo boundary.
//
// The Go archive is built with -tags=libfuzzer,libfuzzer_carchive and
// -gcflags=all=-d=libfuzzer, so the Go compiler emits libFuzzer-compatible
// inline 8-bit counters and comparison hooks while leaving c/machine.c out of
// the archive. c/machine.c is compiled with -fsanitize=fuzzer. At startup each
// side registers its counters with the one libFuzzer engine, which therefore
// retains inputs that make progress in either language.
//
// LLVMFuzzerTestOneInput decodes each input with fuzzMachine.Exec, the
// decoder go test's Machine.Run uses, and panics when the invariant fails.
//
// Build and run it with make fuzz.
package main
