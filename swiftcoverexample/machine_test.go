//go:build darwin

package swiftcoverexample

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/tmc/fuzztape"
	"github.com/tmc/fuzztape-examples/swiftcoverexample/internal/swiftcover"
	"github.com/tmc/fuzztape/corpus"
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

type pair = model.Pair[*sutState, *refModel]

var stepSignals = []byte{0x00, 0x81, 0xa6, 0x50, 0xc3}

var stepInput = fuzztape.OneOf(
	func(t *fuzztape.Tape) byte { return fuzztape.Pick(t, stepSignals) },
	func(t *fuzztape.Tape) byte { return fuzztape.Pick(t, stepSignals) },
	func(t *fuzztape.Tape) byte { return fuzztape.Pick(t, stepSignals) },
	func(t *fuzztape.Tape) byte { return t.Byte() },
)

// stepOp feeds one byte drawn by g to Swift and the reference model and
// fails if the phases they report differ. It is model.Op's comparison,
// built with NewRecordedOp so that Machine.Exec reports each step's byte.
func stepOp(g fuzztape.Gen[byte]) fuzztape.Op[pair] {
	return fuzztape.NewRecordedOp("step", g,
		func(b byte) string { return fmt.Sprintf("%#x", b) },
		func(t *fuzztape.T, p pair, b byte) {
			if got, want := p.SUT.step(b), p.Model.step(b); got != want {
				t.Fatalf("step(%#x) = phase %d, model says %d", b, got, want)
			}
		})
}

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
	Ops:    []fuzztape.Op[pair]{stepOp(stepInput)},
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

// TestSwiftBugCanary checks that the differential test finds the gated
// phase-4 Swift bug, starting from random inputs, and that shrinking keeps
// that failure: the last op is the step(0xc3) on which Swift resets to
// phase 0 where the model reaches phase 4. The shrunk sequence usually is
// exactly the four signal bytes, but shrinking does not always reach it,
// so the test does not require it; see README.md.
//
// The search runs in a child process whose working directory is a
// t.TempDir, so the shrunk input Run saves lands there.
func TestSwiftBugCanary(t *testing.T) {
	if os.Getenv("SWIFTCOVER_BUG_CANARY") == "1" {
		swiftcover.SetBug(true)
		t.Cleanup(func() { swiftcover.SetBug(false) })
		runCanary(t, diffMachine)
		return
	}
	dir := t.TempDir()
	cmd := exec.Command(os.Args[0], "-test.run=^TestSwiftBugCanary$")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "SWIFTCOVER_BUG_CANARY=1")
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("gated Swift bug was not caught; output:\n%s", out)
	}
	b, err := os.ReadFile(filepath.Join(dir, "result.json"))
	if err != nil {
		t.Fatalf("canary child wrote no result (%v); output:\n%s", err, out)
	}
	var r fuzztape.Result
	if err := json.Unmarshal(b, &r); err != nil {
		t.Fatalf("decode result: %v", err)
	}
	var got []string
	for _, rec := range r.Records {
		got = append(got, rec.Name+"("+rec.Args+")")
	}
	t.Logf("shrunk records: %q", got)
	if len(got) == 0 || got[len(got)-1] != "step(0xc3)" {
		t.Errorf("shrunk records = %q, want them to end in step(0xc3)", got)
	}
	if f := r.Failure; f == nil || f.Phase != fuzztape.PhaseApply || f.Op != len(got)-1 {
		t.Errorf("shrunk failure = %+v, want PhaseApply at the last op", f)
	}
}

// runCanary is the child half of a canary test. It runs m from random
// inputs, replays the shrunk input Run saved with Exec, and writes the
// Result to result.json in the working directory for the parent.
func runCanary[S any](t *testing.T, m fuzztape.Machine[S]) {
	m.Name = "canary"
	m.Run(t, 2000)
	seeds, err := corpus.Seeds(filepath.Join("testdata", "fuzz", m.Name))
	if err != nil {
		t.Fatalf("read shrunk input: %v", err)
	}
	if len(seeds) != 1 {
		t.Fatalf("Run saved %d inputs, want 1", len(seeds))
	}
	b, err := json.Marshal(m.Exec(seeds[0]))
	if err != nil {
		t.Fatalf("encode result: %v", err)
	}
	if err := os.WriteFile("result.json", b, 0o644); err != nil {
		t.Fatalf("write result: %v", err)
	}
}
