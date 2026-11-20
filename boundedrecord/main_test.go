package boundedrecord

import (
	"os"
	"runtime"
	"testing"
)

// TestMain runs the tests on one P. budget.Alloc and allocBytes read the
// process-wide allocation counter, and with more than one P the runtime
// starts OS threads while a sequence runs: stopping and restarting the
// world to read the counter wakes idle Ps, and each new thread allocates
// 10–35 KB of runtime state (runtime.allocm) that lands in the count. On
// this package's flake input that noise reached 39280 bytes against an
// 18736-byte ceiling for the fixed decoder. These tests are sequential,
// so one P loses nothing.
func TestMain(m *testing.M) {
	runtime.GOMAXPROCS(1)
	os.Exit(m.Run())
}
