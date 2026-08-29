package ccoverexample

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/tmc/ftusageexample/ccoverexample/internal/ccover"
	"github.com/tmc/fuzztape"
	"github.com/tmc/fuzztape/budget"
)

type handleState struct {
	ledger  budget.Ledger
	handles []uint32
}

func (s *handleState) acquire(t *fuzztape.T, flags byte) {
	id := ccover.AcquireHandle(flags)
	if id != 0 {
		s.handles = append(s.handles, id)
		s.ledger.Acquire("handle")
	}
}

func (s *handleState) release(t *fuzztape.T) {
	if len(s.handles) == 0 {
		return
	}
	id := s.handles[len(s.handles)-1]
	s.handles = s.handles[:len(s.handles)-1]
	if ccover.ReleaseHandle(id) {
		s.ledger.Release("handle")
	}
}

func budgetMachine(leakOnError bool) fuzztape.Machine[*handleState] {
	return fuzztape.Machine[*handleState]{
		Name: "FuzzHandleBudget",
		Init: func(t *fuzztape.T) *handleState {
			budget.Alloc(t, 256, 32768)
			ccover.ResetHandles()
			s := new(handleState)
			t.Cleanup(func() {
				s.ledger.Balanced(t)
			})
			return s
		},
		Ops: []fuzztape.Op[*handleState]{
			{
				Name: "scoped_handle",
				Apply: func(t *fuzztape.T, s *handleState) {
					flags := t.Byte()
					s.acquire(t, flags)
					// Planted bug: error path (flags == 0xff) skips release
					if leakOnError && flags == 0xff {
						return
					}
					s.release(t)
				},
			},
			{
				Name: "acquire_and_release_pair",
				Apply: func(t *fuzztape.T, s *handleState) {
					count := fuzztape.IntRange(1, 3)(t.Tape)
					for range count {
						s.acquire(t, t.Byte())
					}
					for range count {
						s.release(t)
					}
				},
			},
		},
		Check: func(t *fuzztape.T, s *handleState) {
			if got, want := ccover.ActiveHandles(), len(s.handles); got != want {
				t.Fatalf("active handle count mismatch: C=%d, Go=%d", got, want)
			}
		},
		MaxOps: 16,
	}
}

func TestBudgetMachineBalanced(t *testing.T) {
	m := budgetMachine(false)
	m.Run(t, 200)
}

func TestBudgetLeakCanary(t *testing.T) {
	if os.Getenv("BUDGET_LEAK_CANARY") == "1" {
		m := budgetMachine(true)
		// Op 0 (scoped_handle) with flag 0xff takes the leaking error branch
		m.Replay(t, []byte{0, 0xff})
		return
	}

	cmd := exec.Command(os.Args[0], "-test.run=^TestBudgetLeakCanary$")
	cmd.Env = append(os.Environ(), "BUDGET_LEAK_CANARY=1")
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("handle leak was not caught by budget.Ledger; output:\n%s", out)
	}
	if !strings.Contains(string(out), "handle") {
		t.Fatalf("unexpected failure output from budget.Ledger:\n%s", out)
	}
}
