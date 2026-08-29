// fuzztape-combined-libfuzzer fuzzes a C state machine under libFuzzer with
// coverage feedback from both sides of the cgo boundary.
//
// The Go archive is built with -tags=libfuzzer and -gcflags=all=-d=libfuzzer,
// so the Go compiler emits libFuzzer-compatible inline 8-bit counters and
// comparison hooks. c/machine.c is compiled with -fsanitize=fuzzer. At
// startup each side registers its counters with the one libFuzzer engine,
// which therefore retains inputs that make progress in either language.
//
// Build and run it with make fuzz.
package main

/*
#cgo CFLAGS: -I${SRCDIR}/c
#include "machine.h"
*/
import "C"

import (
	"unsafe"

	"github.com/tmc/fuzztape"
)

// maxOps bounds the operations decoded from one input, mirroring
// fuzztape.Machine's MaxOps.
const maxOps = 8

// LLVMFuzzerInitialize forces the Go runtime to finish starting before
// libFuzzer begins. In c-archive mode the runtime bootstraps on its own
// thread, so without this barrier Go's counter registration races
// libFuzzer's startup and the "Loaded N modules" banner may count only the
// C module (the counters still register and guide fuzzing either way).
//
//export LLVMFuzzerInitialize
func LLVMFuzzerInitialize(argc *C.int, argv ***C.char) C.int { return 0 }

// LLVMFuzzerTestOneInput is libFuzzer's entry point, exported directly from
// Go. Each input is decoded by a fuzztape.Tape into a bounded operation
// sequence: reads are strictly front-to-back, so libFuzzer's byte-level
// minimizer shrinks the decoded sequence without knowing it exists.
//
//export LLVMFuzzerTestOneInput
func LLVMFuzzerTestOneInput(data *C.uint8_t, size C.size_t) C.int {
	var input []byte
	if size > 0 {
		input = unsafe.Slice((*byte)(unsafe.Pointer(data)), int(size))
	}
	t := fuzztape.New(input)

	C.machine_reset()
	for range maxOps {
		if t.Done() {
			break
		}
		C.machine_step(C.uint8_t(t.Byte()))
		if C.machine_revoked_commit() != 0 {
			panic("C machine committed a privileged write after revocation")
		}
	}
	return 0
}

func main() {}
