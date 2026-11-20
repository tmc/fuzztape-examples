package main

/*
#include "c/machine.h"
*/
import "C"

import (
	"strconv"
	"unsafe"

	"github.com/tmc/fuzztape"
	"github.com/tmc/fuzztape/model"
)

// maxOps bounds the operations decoded from one input. It matches
// ccoverexample's machine, so a tape means the same sequence there.
const maxOps = 8

// step returns the machine's one op: draw an input byte, record it, and
// hand it to apply. Both machines below are built from it, so they decode
// a tape identically: one op-selector byte (IntN(1), which is 0 whatever
// it reads) followed by the input byte. That is the layout
// ccoverexample's machine uses, so crash tapes move between the two
// engines without translation. Selectors of 4 or more consume eight
// extra bytes.
func step[S any](apply func(t *fuzztape.T, s S, input byte)) fuzztape.Op[S] {
	return fuzztape.NewRecordedOp("step", (*fuzztape.Tape).Byte,
		func(b byte) string { return strconv.Itoa(int(b)) }, apply)
}

// checkCommit is the invariant both machines check after every step.
func checkCommit(t *fuzztape.T) {
	if C.machine_revoked_commit() != 0 {
		t.Fatalf("C machine committed a privileged write after revocation")
	}
}

// cMachine is the C state machine. Its state lives in c/machine.c.
type cMachine struct{}

func (m *cMachine) step(input byte) int {
	C.machine_step(C.uint8_t(input))
	return m.phase()
}

func (*cMachine) phase() int { return int(C.machine_phase()) }

func newCMachine(*fuzztape.T) *cMachine {
	C.machine_reset()
	return new(cMachine)
}

// fuzzMachine is what libFuzzer runs. It holds no Go copy of the C state,
// so every intermediate phase is visible to libFuzzer only as C coverage.
var fuzzMachine = fuzztape.Machine[*cMachine]{
	Init: newCMachine,
	Ops: []fuzztape.Op[*cMachine]{
		step(func(t *fuzztape.T, m *cMachine, input byte) { m.step(input) }),
	},
	Check:  func(t *fuzztape.T, _ *cMachine) { checkCommit(t) },
	MaxOps: maxOps,
}

// refModel is a Go reference for the C transitions.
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

type pair = model.Pair[*cMachine, *refModel]

// diffMachine runs the same ops as fuzzMachine and also compares every
// phase with refModel. It runs only under go test: in the fuzzer, the
// model's branches would hand libFuzzer the phases as Go coverage.
var diffMachine = fuzztape.Machine[pair]{
	Init: model.Init(newCMachine, func(*fuzztape.T) *refModel { return new(refModel) }),
	Ops: []fuzztape.Op[pair]{
		step(func(t *fuzztape.T, p pair, input byte) {
			if got, want := p.SUT.step(input), p.Model.step(input); got != want {
				t.Fatalf("step(%d): C phase %d, model phase %d", input, got, want)
			}
		}),
	},
	Check:  func(t *fuzztape.T, _ pair) { checkCommit(t) },
	MaxOps: maxOps,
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
// Go. It runs the input through fuzzMachine.Exec, the decoder Machine.Run
// and Machine.Fuzz use, and panics on a failure, because a crash is what
// libFuzzer records. Tape reads are strictly front-to-back, so libFuzzer's
// byte-level minimizer shrinks the decoded sequence without knowing it
// exists.
//
//export LLVMFuzzerTestOneInput
func LLVMFuzzerTestOneInput(data *C.uint8_t, size C.size_t) C.int {
	var input []byte
	if size > 0 {
		input = unsafe.Slice((*byte)(unsafe.Pointer(data)), int(size))
	}
	if f := fuzzMachine.Exec(input).Failure; f != nil {
		panic(f.Message)
	}
	return 0
}

// callTestOneInput calls LLVMFuzzerTestOneInput as libFuzzer would. It is
// for tests, which cannot use cgo types.
func callTestOneInput(input []byte) {
	var p *C.uint8_t
	if len(input) != 0 {
		p = (*C.uint8_t)(unsafe.Pointer(unsafe.SliceData(input)))
	}
	LLVMFuzzerTestOneInput(p, C.size_t(len(input)))
}

func main() {}
