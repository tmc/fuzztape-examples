package ccover

/*
#include "bridge.h"
*/
import "C"

import "unsafe"

const (
	Buckets    = int(C.fuzztape_cov_buckets)
	MaxHandles = int(C.ccover_max_handles)
)

// Reset clears the recorder and the target state before one tape runs.
func Reset() {
	C.ccover_machine_reset()
	C.fuzztape_cov_reset()
}

// ResetMachine clears only the C state machine, leaving coverage counters untouched.
func ResetMachine() {
	C.ccover_machine_reset()
}

// ResetCoverage clears only the C coverage counters, leaving target state untouched.
func ResetCoverage() {
	C.fuzztape_cov_reset()
}

// Step advances the target state machine by one byte.
func Step(b byte) { C.ccover_machine_step(C.uint8_t(b)) }

// Depth reports the deepest target-only branch reached by the last tape.
func Depth() int { return int(C.ccover_machine_depth()) }

// Phase reports the current target state. It is an observation point for
// reporting; the fuzz feedback path does not read it.
func Phase() int { return int(C.ccover_machine_phase()) }

// RevokedCommit reports the planted authorization canary in the C target.
func RevokedCommit() bool { return C.ccover_machine_revoked_commit() != 0 }

// Snapshot copies raw, never-zero C counters into dst.
func Snapshot(dst []byte) {
	if len(dst) != Buckets {
		panic("ccover: wrong snapshot size")
	}
	C.fuzztape_cov_snapshot((*C.uint8_t)(unsafe.Pointer(&dst[0])), C.size_t(len(dst)))
}

// GuardCount reports how many sanitizer guards the linked target registered.
// A build with more guards than [Buckets] cannot be reported as collision-free.
func GuardCount() int { return int(C.fuzztape_cov_guard_count()) }

// Occupied reports how many buckets hold a nonzero count.
func Occupied() int { return int(C.fuzztape_cov_occupied()) }

// ResetHandles clears the C handle table.
func ResetHandles() {
	C.ccover_handles_reset()
}

// AcquireHandle allocates a handle in C.
func AcquireHandle(flags byte) uint32 {
	return uint32(C.ccover_handle_acquire(C.uint8_t(flags)))
}

// ReleaseHandle releases a handle in C.
func ReleaseHandle(id uint32) bool {
	return C.ccover_handle_release(C.uint32_t(id)) == 0
}

// ActiveHandles reports the number of active handles in C.
func ActiveHandles() int {
	return int(C.ccover_active_handles())
}
