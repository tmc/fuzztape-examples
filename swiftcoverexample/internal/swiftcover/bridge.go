//go:build darwin

package swiftcover

/*
#include "recorder.h"
void swiftcover_reset(void);
void swiftcover_step(uint8_t input);
int32_t swiftcover_phase(void);
void swiftcover_set_bug(int32_t enabled);
*/
import "C"

// Buckets is the size of the shared C recorder's counter vector.
const Buckets = int(C.fuzztape_cov_buckets)

// Reset clears target state, then counters, before a synchronous input.
func Reset() {
	C.swiftcover_reset()
	C.fuzztape_cov_reset()
}

// Step passes a byte to the Swift state machine.
func Step(b byte) { C.swiftcover_step(C.uint8_t(b)) }

// Phase returns the target state for assertions outside coverage measurement.
func Phase() int { return int(C.swiftcover_phase()) }

// SetBug enables or disables the gated phase-4 transition bug in Swift.
// Callers that enable it should restore SetBug(false) when done.
func SetBug(enabled bool) {
	if enabled {
		C.swiftcover_set_bug(1)
		return
	}
	C.swiftcover_set_bug(0)
}

// Snapshot returns a copy of the raw counters without calling Swift.
func Snapshot() [Buckets]byte {
	var dst [Buckets]byte
	C.fuzztape_cov_snapshot((*C.uint8_t)(&dst[0]), C.size_t(len(dst)))
	return dst
}

// GuardCount reports the number of instrumented edges registered at load time.
func GuardCount() int { return int(C.fuzztape_cov_guard_count()) }
