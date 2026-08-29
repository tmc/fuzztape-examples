package ccoverexample

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/tmc/ftusageexample/ccoverexample/internal/ccover"
	"github.com/tmc/fuzztape"
	"github.com/tmc/fuzztape/model"
)

// sutState wraps the C state machine under test.
type sutState struct{}

func (s *sutState) step(input byte) int {
	ccover.Step(input)
	return ccover.Phase()
}

// refModel is the pure Go reference implementation of the C state machine.
// It is obviously correct and tracks expected state transitions.
type refModel struct {
	phase int
}

func newRefModel() *refModel {
	return &refModel{phase: 0}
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

var machine = fuzztape.Machine[pair]{
	Name: "FuzzMachine",
	Init: model.Init(
		func(t *fuzztape.T) *sutState {
			ccover.Reset()
			return new(sutState)
		},
		func(t *fuzztape.T) *refModel {
			return newRefModel()
		},
	),
	Ops: []fuzztape.Op[pair]{
		model.Op("step", func(t *fuzztape.Tape) byte { return t.Byte() },
			(*sutState).step,
			(*refModel).step,
		),
	},
	Check: func(t *fuzztape.T, p pair) {
		if ccover.RevokedCommit() {
			t.Fatalf("C target committed a privileged write after revocation")
		}
	},
	MaxOps: 8,
}

func FuzzMachine(f *testing.F) {
	// Each operation consumes one selector and one C input byte. The canary
	// needs five operations: open, authenticate, stage, revoke, commit.
	// The seed opens the transaction only. C feedback must retain the four
	// remaining C-only prefixes before it can reach the canary.
	f.Add([]byte{0, 1})
	machine.Fuzz(f)
}

func TestMachine(t *testing.T) {
	machine.Run(t, 2000)
}

func TestReplayDeepPath(t *testing.T) {
	input := []byte{0, 1, 0, 2, 0, 3}
	machine.Replay(t, input)
	if got := ccover.Depth(); got != 3 {
		t.Fatalf("depth after replay = %d, want 3", got)
	}
}

func TestRevokedCommitCanary(t *testing.T) {
	input := []byte{0, 1, 0, 2, 0, 3, 0, 1, 0, 2}
	if os.Getenv("CCOVER_CANARY") == "1" {
		machine.Replay(t, input)
		return
	}

	cmd := exec.Command(os.Args[0], "-test.run=^TestRevokedCommitCanary$")
	cmd.Env = append(os.Environ(), "CCOVER_CANARY=1")
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("planted C authorization bug was not found; output:\n%s", out)
	}
	if !strings.Contains(string(out), "committed a privileged write after revocation") {
		t.Fatalf("canary failed without the C oracle:\n%s", out)
	}
}

func TestDifferentialWrongAnswerCanary(t *testing.T) {
	if os.Getenv("CCOVER_DIFF_CANARY") == "1" {
		buggyMachine := fuzztape.Machine[pair]{
			Init: model.Init(
				func(t *fuzztape.T) *sutState { ccover.Reset(); return new(sutState) },
				func(t *fuzztape.T) *refModel { return &refModel{phase: 99} },
			),
			Ops:    machine.Ops,
			Check:  machine.Check,
			MaxOps: 8,
		}
		buggyMachine.Replay(t, []byte{0, 1})
		return
	}

	cmd := exec.Command(os.Args[0], "-test.run=^TestDifferentialWrongAnswerCanary$")
	cmd.Env = append(os.Environ(), "CCOVER_DIFF_CANARY=1")
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("differential wrong-answer bug was not found; output:\n%s", out)
	}
	if !strings.Contains(string(out), "step") {
		t.Fatalf("differential failure output missing op name; output:\n%s", out)
	}
}
