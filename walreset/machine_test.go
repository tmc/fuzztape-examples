package walreset

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/tmc/fuzztape"
	"github.com/tmc/fuzztape/sched"
)

// machine starts immediately after the first complete checkpoint in
// SQLite's documented sequence. A second checkpoint snapshots the old
// WAL, then yields. A writer can reset the WAL in that gap.
type machineState struct {
	sched        *sched.Scheduler
	store        *store
	checkpointed bool
	written      bool
}

func machine(buggy bool) fuzztape.Machine[*machineState] {
	return fuzztape.Machine[*machineState]{
		Bubble: true,
		Init: func(t *fuzztape.T) *machineState {
			s := sched.New(t)
			return &machineState{sched: s, store: newStore(s, buggy)}
		},
		Ops: []fuzztape.Op[*machineState]{
			{
				Name: "checkpoint",
				When: func(s *machineState) bool { return !s.checkpointed },
				Apply: func(t *fuzztape.T, s *machineState) {
					s.checkpointed = true
					s.sched.Go("checkpoint", s.store.checkpoint)
				},
			},
			{
				Name: "write",
				When: func(s *machineState) bool {
					return s.checkpointed && !s.written && s.sched.Parked() == 1
				},
				Apply: func(t *fuzztape.T, s *machineState) {
					s.written = true
					s.sched.Go("writer", s.store.write)
				},
			},
			sched.StepOp("step", func(s *machineState) *sched.Scheduler { return s.sched }),
		},
		Check: func(t *fuzztape.T, s *machineState) {
			got, want := s.store.claimedBackfill(), s.store.copiedBackfill()
			if got > want {
				t.Fatalf("WAL-index claims %d copied frames, but only %d were copied from this WAL generation after schedule [%s]", got, want, s.sched)
			}
		},
	}
}

// TestFixedWALResetPasses is the negative control. On a reset, the
// fixed checkpoint discards its stale view rather than advancing the
// new WAL's backfill mark.
func TestFixedWALResetPasses(t *testing.T) {
	machine(false).Run(t, 200)
}

func FuzzWALReset(f *testing.F) { machine(false).Fuzz(f) }

// TestWALResetCanary proves that the schedule is capable of exposing
// the historical bug. It runs the vulnerable model in a child because
// the failing invariant is the intended result.
func TestWALResetCanary(t *testing.T) {
	if os.Getenv("FUZZTAPE_CANARY") == "1" {
		machine(true).Run(t, 200)
		return
	}
	out, err := child(t, "^TestWALResetCanary$")
	if err == nil {
		t.Fatalf("WAL-reset race not found; output:\n%s", out)
	}
	for _, want := range []string{"WAL-index claims", "op sequence", "shrunk failing input"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q; output:\n%s", want, out)
		}
	}
}

func child(t *testing.T, run string) (string, error) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run", run, "-test.v")
	cmd.Env = append(os.Environ(), "FUZZTAPE_CANARY=1")
	out, err := cmd.CombinedOutput()
	return string(out), err
}
