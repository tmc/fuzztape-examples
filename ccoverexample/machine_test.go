package ccoverexample

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/tmc/ftusageexample/ccoverexample/internal/ccover"
	"github.com/tmc/fuzztape"
)

type machineState struct{}

var machine = fuzztape.Machine[*machineState]{
	Init: func(t *fuzztape.T) *machineState {
		ccover.Reset()
		return new(machineState)
	},
	Ops: []fuzztape.Op[*machineState]{
		{Name: "step", Apply: func(t *fuzztape.T, _ *machineState) {
			ccover.Step(t.Tape.Byte())
		}},
	},
	Check: func(t *fuzztape.T, _ *machineState) {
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
