// Package swiftcover bridges Go tests and fuzz harnesses to the instrumented
// Swift target dylib and shared 256-bucket sanitizer coverage recorder on macOS.
//
// The Swift state machine and coverage counters are process-global and
// synchronous. Callers must not invoke Reset, Step, Phase, SetBug, or Snapshot
// concurrently from multiple goroutines in the same process.
package swiftcover
