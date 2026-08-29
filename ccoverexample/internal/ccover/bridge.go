package ccover

/*
#include "bridge.h"
*/
import "C"

import "unsafe"

const Buckets = int(C.fuzztape_cov_buckets)

// Reset clears the recorder and the target state before one tape runs.
func Reset() {
	C.ccover_machine_reset()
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
