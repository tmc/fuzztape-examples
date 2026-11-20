// Copyright 2021 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package fuzz

import (
	"fmt"
	"math/bits"
	_ "unsafe"
)

// externalCoverage is an optional, process-local coverage provider. It is an
// experiment-only internal interface selected by ccoverexample's overlay.
type externalCoverage struct {
	size     int
	reset    func()
	snapshot func([]byte)
}

// ResetCoverage sets all of the counters for each edge of the instrumented
// source code to 0.
func ResetCoverage() {
	coverageStarted = true
	cov := coverage()
	clear(cov)
	if external.size != 0 {
		external.reset()
	}
}

// SnapshotCoverage copies the current counter values into coverageSnapshot,
// preserving them for later inspection. SnapshotCoverage also rounds each
// counter down to the nearest power of two. This lets the coordinator store
// multiple values for each counter by OR'ing them together.
func SnapshotCoverage() {
	coverageStarted = true
	cov := coverage()
	for i, b := range cov {
		coverageSnapshot[i] = pow2Table[b]
	}
	if external.size == 0 {
		return
	}
	raw := coverageSnapshot[len(cov):]
	external.snapshot(raw)
	for i, b := range raw {
		raw[i] = pow2Table[b]
	}
}

// RegisterExternalCoverage installs the one external coverage provider used
// by this version-pinned experiment. It is not a supported Go API.
//
//go:linkname RegisterExternalCoverage
func RegisterExternalCoverage(size int, reset func(), snapshot func([]byte)) {
	if coverageStarted {
		panic("internal/fuzz: external coverage registered after fuzzing started")
	}
	if external.size != 0 {
		panic("internal/fuzz: external coverage already registered")
	}
	if size <= 0 || size > 64<<10 || reset == nil || snapshot == nil {
		panic("internal/fuzz: invalid external coverage provider")
	}
	external = externalCoverage{size: size, reset: reset, snapshot: snapshot}
	coverageSnapshot = make([]byte, len(coverage())+size)
	coverageEnabled = true
}

func coverageSize() int {
	coverageStarted = true
	return len(coverageSnapshot)
}

// diffCoverage returns a set of bits set in snapshot but not in base.
// If there are no new bits set, diffCoverage returns nil.
func diffCoverage(base, snapshot []byte) []byte {
	if len(base) != len(snapshot) {
		panic(fmt.Sprintf("the number of coverage bits changed: before=%d, after=%d", len(base), len(snapshot)))
	}
	found := false
	for i := range snapshot {
		if snapshot[i]&^base[i] != 0 {
			found = true
			break
		}
	}
	if !found {
		return nil
	}
	diff := make([]byte, len(snapshot))
	for i := range diff {
		diff[i] = snapshot[i] &^ base[i]
	}
	return diff
}

// countNewCoverageBits returns the number of bits set in snapshot that are not
// set in base.
func countNewCoverageBits(base, snapshot []byte) int {
	n := 0
	for i := range snapshot {
		n += bits.OnesCount8(snapshot[i] &^ base[i])
	}
	return n
}

// isCoverageSubset returns true if all the base coverage bits are set in
// snapshot.
func isCoverageSubset(base, snapshot []byte) bool {
	for i, v := range base {
		if v&snapshot[i] != v {
			return false
		}
	}
	return true
}

// hasCoverageBit returns true if snapshot has at least one bit set that is
// also set in base.
func hasCoverageBit(base, snapshot []byte) bool {
	for i := range snapshot {
		if snapshot[i]&base[i] != 0 {
			return true
		}
	}
	return false
}

func countBits(cov []byte) int {
	n := 0
	for _, c := range cov {
		n += bits.OnesCount8(c)
	}
	return n
}

var (
	// coverageEnabled is set in this package's init function, not by a
	// variable initializer: a linkname caller can register external coverage
	// before that runs, and an initializer would overwrite the true it set.
	coverageEnabled  bool
	coverageSnapshot []byte
	coverageStarted  bool
	external         externalCoverage

	// _counters and _ecounters mark the start and end, respectively, of where
	// the 8-bit coverage counters reside in memory. They're known to cmd/link,
	// which specially assigns their addresses for this purpose.
	_counters, _ecounters [0]byte

	// lookup table for faster power of two rounding
	pow2Table [256]byte
)

func init() {
	// A linkname caller can register before this package's init function runs.
	// Preserve the true coverageEnabled and resized snapshot it installed.
	if len(coverage()) > 0 {
		coverageEnabled = true
	}
	if coverageSnapshot == nil {
		coverageSnapshot = make([]byte, len(coverage()))
	}
	for i := range pow2Table {
		b := byte(i)
		b |= b >> 1
		b |= b >> 2
		b |= b >> 4
		b -= b >> 1
		pow2Table[i] = b
	}
}
