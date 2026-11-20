// Fuzztape-c-libfuzzer fuzzes a C packet parser with libFuzzer, using a
// fuzztape Machine to decode each libFuzzer input into a sequence of
// parser operations.
//
// libFuzzer owns the input loop, and its coverage feedback comes from
// c/parser.c, compiled with -fsanitize=fuzzer,address,undefined. The Go
// side is a -buildmode=c-archive library exporting FuzzTapeOneInput, which
// runs the input through parserMachine.Exec and panics on a failure. go
// test runs the same machine through Machine.Run and Machine.Fuzz, so an
// input decodes to the same operations under either engine.
//
// Build and run it with make fuzz.
package main
