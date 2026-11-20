// fuzztape-combined-libfuzzer fuzzes a C state machine under libFuzzer with
// coverage feedback from both sides of the cgo boundary.
//
// The Go archive is built with -tags=libfuzzer,libfuzzer_carchive and
// -gcflags=all=-d=libfuzzer, so the Go compiler emits libFuzzer-compatible
// inline 8-bit counters and comparison hooks while leaving c/machine.c out of
// the archive. c/machine.c is compiled with -fsanitize=fuzzer. At startup each
// side registers its counters with the one libFuzzer engine, which therefore
// retains inputs that make progress in either language.
//
// Build and run it with make fuzz.
package main

/*
#include "c/machine.h"
*/
import "C"

import (
	"unsafe"

	"github.com/tmc/fuzztape"
	"github.com/tmc/fuzztape/model"
)

// maxOps bounds the operations decoded from one input, mirroring
// ccoverexample's fuzztape.Machine MaxOps.
const maxOps = 8

type sutState struct{}

func (*sutState) step(input byte) int {
	C.machine_step(C.uint8_t(input))
	return int(C.machine_phase())
}

// refModel is the pure Go reference implementation of the C state machine
// transitions, used for differential testing in go test.
type refModel struct {
	phase int
}

func (m *refModel) step(input byte) int {
	switch {
	case m.phase == 0 && input == 1:
		m.phase = 1
	case m.phase == 1 && input == 2:
		m.phase = 2
	case m.phase == 2 && input == 3:
		m.phase = 3
	case m.phase == 3 && input == 1:
		m.phase = 4
	case input == 0:
		m.phase = 0
	}
	return m.phase
}

type pair = model.Pair[*sutState, *refModel]

// combinedMachine matches ccoverexample's single-op fuzztape.Machine layout
// (2 bytes per step: op selector + input byte), so crash tapes are portable
// between both engines without translation.
var combinedMachine = fuzztape.Machine[pair]{
	Init: model.Init(
		func(t *fuzztape.T) *sutState {
			C.machine_reset()
			return new(sutState)
		},
		func(t *fuzztape.T) *refModel {
			return new(refModel)
		},
	),
	Ops: []fuzztape.Op[pair]{
		model.Op("step", func(t *fuzztape.Tape) byte { return t.Byte() },
			(*sutState).step,
			(*refModel).step,
		),
	},
	Check: func(t *fuzztape.T, _ pair) {
		if C.machine_revoked_commit() != 0 {
			t.Fatalf("C machine committed a privileged write after revocation")
		}
	},
	MaxOps: maxOps,
}

func machinePhase() int {
	return int(C.machine_phase())
}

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
// sequence using the same op-selector layout as combinedMachine and
// ccoverexample's fuzztape.Machine: reads are strictly front-to-back, so
// libFuzzer's byte-level minimizer shrinks the decoded sequence without
// knowing it exists.
//
//export LLVMFuzzerTestOneInput
func LLVMFuzzerTestOneInput(data *C.uint8_t, size C.size_t) C.int {
	var input []byte
	if size > 0 {
		input = unsafe.Slice((*byte)(unsafe.Pointer(data)), int(size))
	}
	replayTape(input)
	return 0
}

// runLLVMFuzzerTestOneInput invokes the exported libFuzzer entry point from Go tests.
func runLLVMFuzzerTestOneInput(input []byte) {
	var p *C.uint8_t
	if len(input) != 0 {
		p = (*C.uint8_t)(unsafe.Pointer(unsafe.SliceData(input)))
	}
	LLVMFuzzerTestOneInput(p, C.size_t(len(input)))
}

// replayTape executes the tape-decoded operations against the C machine using
// the exact op-selector layout of combinedMachine (and ccoverexample's
// fuzztape.Machine): IntN(1) selector followed by the step input byte.
// Intermediate states stay strictly inside c/machine.c so libFuzzer learns
// them from C instrumentation rather than a Go shadow model.
func replayTape(input []byte) {
	t := fuzztape.New(input)
	C.machine_reset()
	for range maxOps {
		if t.Done() {
			break
		}
		_ = t.IntN(len(combinedMachine.Ops))
		C.machine_step(C.uint8_t(t.Byte()))
		if C.machine_revoked_commit() != 0 {
			panic("C machine committed a privileged write after revocation")
		}
	}
}

func main() {}
