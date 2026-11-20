//go:build darwin

package swiftcoverexample

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tmc/ftusageexample/swiftcoverexample/internal/swiftcover"
	"github.com/tmc/fuzztape"
	"github.com/tmc/fuzztape/model"
)

// fuzzMachine drives only Swift; Go never observes phase so branch feedback
// must come from Swift sanitizer counters rather than a Go-side oracle.
var fuzzMachine = fuzztape.Machine[struct{}]{
	Init: func(t *fuzztape.T) struct{} {
		swiftcover.Reset()
		return struct{}{}
	},
	Ops: []fuzztape.Op[struct{}]{
		{Name: "step", Apply: func(t *fuzztape.T, _ struct{}) {
			swiftcover.Step(t.Byte())
		}},
	},
	MaxOps: 8,
}

// FuzzMachine exercises the Swift state machine without Go oracle branches.
func FuzzMachine(f *testing.F) {
	f.Add([]byte{0, 0x81})
	fuzzMachine.Fuzz(f)
}

type sutState struct{}

func (*sutState) step(b byte) int {
	swiftcover.Step(b)
	return swiftcover.Phase()
}

func (*sutState) phase() int {
	return swiftcover.Phase()
}

// refModel is the pure Go reference implementation of swiftsource/target.swift.
type refModel struct {
	phase int
}

func (m *refModel) step(input byte) int {
	switch {
	case input == 0:
		m.phase = 0
	case m.phase == 0 && input == 0x81:
		m.phase = 1
	case m.phase == 1 && input == 0xa6:
		m.phase = 2
	case m.phase == 2 && input == 0x50:
		m.phase = 3
	case m.phase == 3 && input == 0xc3:
		m.phase = 4
	}
	return m.phase
}

func (m *refModel) currentPhase() int {
	return m.phase
}

type pair = model.Pair[*sutState, *refModel]

var stepSignals = []byte{0x00, 0x81, 0xa6, 0x50, 0xc3}

var stepInput = fuzztape.OneOf(
	func(t *fuzztape.Tape) byte { return fuzztape.Pick(t, stepSignals) },
	func(t *fuzztape.Tape) byte { return fuzztape.Pick(t, stepSignals) },
	func(t *fuzztape.Tape) byte { return fuzztape.Pick(t, stepSignals) },
	func(t *fuzztape.Tape) byte { return t.Byte() },
)

// diffMachine compares Swift Step/Phase against refModel. Kept separate from
// fuzzMachine so Go oracle branches do not pollute Swift coverage feedback.
var diffMachine = fuzztape.Machine[pair]{
	Init: model.Init(
		func(t *fuzztape.T) *sutState {
			swiftcover.Reset()
			return new(sutState)
		},
		func(t *fuzztape.T) *refModel {
			return new(refModel)
		},
	),
	Ops: []fuzztape.Op[pair]{
		model.Op("step", stepInput, (*sutState).step, (*refModel).step),
	},
	Check:  model.Equal((*sutState).phase, (*refModel).currentPhase),
	MaxOps: 20,
}

func TestMachine(t *testing.T) {
	swiftcover.SetBug(false)
	diffMachine.Run(t, 2000)
}

func TestReplay(t *testing.T) {
	swiftcover.SetBug(false)
	fuzzMachine.Replay(t, []byte{0, 0x81, 0, 0xa6, 0, 0x50, 0, 0xc3})
	if got := swiftcover.Phase(); got != 4 {
		t.Fatalf("phase = %d, want 4", got)
	}
	fuzzMachine.Replay(t, []byte{0, 0x81, 0, 0xa6, 0, 0x50, 0, 0xc3, 0, 0x00})
	if got := swiftcover.Phase(); got != 0 {
		t.Fatalf("phase after 0x00 reset = %d, want 0", got)
	}
}

func TestSwiftBugCanary(t *testing.T) {
	if os.Getenv("SWIFTCOVER_BUG_CANARY") == "1" {
		swiftcover.SetBug(true)
		t.Cleanup(func() { swiftcover.SetBug(false) })
		m := diffMachine
		m.Name = ""
		m.Run(t, 2000)
		return
	}

	tmp := t.TempDir()
	cmd := exec.Command(os.Args[0], "-test.run=^TestSwiftBugCanary$", "-fuzztape.seed=1")
	cmd.Dir = tmp
	env := make([]string, 0, len(os.Environ())+1)
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "SWIFTCOVER_BUG_CANARY=") {
			env = append(env, kv)
		}
	}
	cmd.Env = append(env, "SWIFTCOVER_BUG_CANARY=1")
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("gated Swift bug was not caught; output:\n%s", out)
	}
	got := string(out)
	if !strings.Contains(got, "step") || !strings.Contains(got, "0") || !strings.Contains(got, "4") {
		t.Fatalf("canary failed without expected step mismatch:\n%s", got)
	}
	if _, err := os.Stat(filepath.Join(tmp, "testdata")); !os.IsNotExist(err) {
		t.Fatalf("canary wrote unexpected testdata in %s", tmp)
	}
}
