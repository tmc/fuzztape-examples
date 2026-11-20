//go:build darwin && swiftcoveroverlay

package swiftcover

import _ "unsafe"

//go:linkname registerExternalCoverage internal/fuzz.RegisterExternalCoverage
func registerExternalCoverage(size int, reset func(), snapshot func([]byte))

func init() {
	registerExternalCoverage(Buckets, Reset, snapshotCoverage)
}

func snapshotCoverage(dst []byte) {
	if len(dst) != Buckets {
		panic("swiftcover: wrong snapshot size")
	}
	if zeroCoverage {
		clear(dst)
		return
	}
	counters := Snapshot()
	copy(dst, counters[:])
}
