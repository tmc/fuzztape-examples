//go:build ccoveroverlay && ccoverzero

package ccover

import _ "unsafe"

//go:linkname registerExternalCoverage internal/fuzz.RegisterExternalCoverage
func registerExternalCoverage(size int, reset func(), snapshot func([]byte))

func init() {
	registerExternalCoverage(Buckets, ResetCoverage, func(dst []byte) { clear(dst) })
}
