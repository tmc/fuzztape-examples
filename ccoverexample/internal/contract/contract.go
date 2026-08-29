// Package contract models the fixed-vector rules of the pinned overlay.
//
// It is a unit-test aid only. The actual implementation is the copied
// internal/fuzz overlay, which must be built with its pinned toolchain.
package contract

import "fmt"

// Combined appends bucketized external counters to Go counters.
func Combined(goCounters, external []byte) []byte {
	out := make([]byte, len(goCounters)+len(external))
	for i, b := range goCounters {
		out[i] = bucket(b)
	}
	for i, b := range external {
		out[len(goCounters)+i] = bucket(b)
	}
	return out
}

func bucket(b byte) byte {
	b |= b >> 1
	b |= b >> 2
	b |= b >> 4
	return b - b>>1
}

// CheckWorkerSize models the size agreement between a coordinator and a
// worker. The overlay performs no check at this point: the real safeguards
// are the worker's "unexpected size for CoverageData" path and the length
// panic in diffCoverage. This function states the invariant they enforce.
func CheckWorkerSize(coordinator, worker int) error {
	if coordinator != worker {
		return fmt.Errorf("internal/fuzz: coverage vector size mismatch: coordinator=%d worker=%d", coordinator, worker)
	}
	return nil
}
