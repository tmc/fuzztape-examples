// Package swiftcoverexample demonstrates gathering coverage from a Swift state
// machine called from Go via cgo on macOS.
//
// Two separate paths are exercised:
//
//   - Live edge feedback: Swift LLVM IR compiled with Clang sanitizer coverage
//     into the shared 256-bucket C recorder, optionally wired into Go's native
//     fuzz driver via the pinned internal/fuzz overlay.
//   - Offline source coverage: Swift profile instrumentation flushed explicitly
//     from Go and exported through llvm-profdata and llvm-cov.
//
// Run the example through its helper scripts, which build the Swift dylib and
// supply CGO_LDFLAGS:
//
//	./scripts/test-local.sh
//	SWIFTCOVER_MODE=profile ./scripts/test-local.sh
//	./scripts/check-controls.sh
package swiftcoverexample
