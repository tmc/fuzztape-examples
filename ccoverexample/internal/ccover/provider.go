//go:build ccoveroverlay && !ccoverzero

package ccover

import _ "unsafe"

// registerExternalCoverage is supplied only by the two-file internal/fuzz
// overlay. Building this tag without that overlay must fail at link time.
//
//go:linkname registerExternalCoverage internal/fuzz.RegisterExternalCoverage
func registerExternalCoverage(size int, reset func(), snapshot func([]byte))

func init() {
	registerExternalCoverage(Buckets, ResetCoverage, Snapshot)
}
