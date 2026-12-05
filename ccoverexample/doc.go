// Package ccoverexample is a research prototype demonstrating two things
// across a cgo boundary:
//
//   - Stock-Go fuzztape testing of a C library (model.Pair differential
//     testing, budget.Ledger.Check C handle-leak detection, and repro.File
//     regression generation), run via scripts/test-local.sh on any released
//     Go toolchain.
//   - Feeding Clang -fsanitize-coverage=trace-pc-guard C edge counters back
//     into Go's native "go test -fuzz" engine through a hash-pinned
//     internal/fuzz overlay, run via scripts/run-matrix.sh.
//
// Because csource/target.c is compiled outside the Go package and passed
// through CGO_LDFLAGS, a bare "go test ./..." fails at link time; run
// scripts/test-local.sh instead. For production combined Go+C coverage on
// a stock toolchain, see the sibling combined-libfuzzer module.
package ccoverexample
