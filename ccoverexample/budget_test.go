package ccoverexample

import (
	"os"
	"slices"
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
	if id == 0 {
		if len(s.handles) < ccover.MaxHandles {
			t.Fatalf("AcquireHandle returned 0 with only %d/%d handles active", len(s.handles), ccover.MaxHandles)
		}
		return
	}
	if slices.Contains(s.handles, id) {
		t.Fatalf("AcquireHandle returned duplicate id %d (active=%v)", id, s.handles)
	}
	s.handles = append(s.handles, id)
	s.ledger.Acquire("handle")
}

func (s *handleState) releaseID(id uint32) {
	if idx := slices.Index(s.handles, id); idx >= 0 {
		s.handles = slices.Delete(s.handles, idx, idx+1)
	}
	if ccover.ReleaseHandle(id) {
		s.ledger.Release("handle")
	}
}

var budgetMachine = fuzztape.Machine[*handleState]{
	Name: "FuzzHandleBudget",
	Init: func(t *fuzztape.T) *handleState {
		budget.Alloc(t, 256, 32768)
		ccover.ResetHandles()
		s := new(handleState)
		// Register Balanced first so it runs after the cleanup drain (LIFO).
		s.ledger.Balanced(t)
		t.Cleanup(func() {
			for len(s.handles) > 0 {
				s.releaseID(s.handles[len(s.handles)-1])
			}
		})
		return s
	},
	Ops: []fuzztape.Op[*handleState]{
		{
			Name:   "acquire",
			Weight: 3,
			Apply: func(t *fuzztape.T, s *handleState) {
				// IntN(256) skews toward boundary bytes including 0 and 0xff.
				flags := byte(t.IntN(256))
				s.acquire(t, flags)
			},
		},
		fuzztape.OpOver("release",
			func(s *handleState) []uint32 { return s.handles },
			func(t *fuzztape.T, s *handleState, id uint32) {
				s.releaseID(id)
			},
		),
	},
	Check: func(t *fuzztape.T, s *handleState) {
		if got, want := ccover.ActiveHandles(), len(s.handles); got != want {
			t.Fatalf("active handle count mismatch: C=%d, Go=%d", got, want)
		}
	},
	MaxOps: 28,
}

func FuzzHandleBudget(f *testing.F) {
	f.Add([]byte{0, 1, 0, 2, 1, 0})
	budgetMachine.Fuzz(f)
}

func TestBudgetMachineBalanced(t *testing.T) {
	peak := 0
	m := budgetMachine
	origCheck := m.Check
	m.Check = func(t *fuzztape.T, s *handleState) {
		if origCheck != nil {
			origCheck(t, s)
		}
		if n := len(s.handles); n > peak {
			peak = n
		}
	}
	m.Run(t, 500)
	if peak < ccover.MaxHandles {
		t.Fatalf("handle budget test reached peak=%d active handles, want %d (CCOVER_MAX_HANDLES)", peak, ccover.MaxHandles)
	}
}

func TestBudgetLeakCanary(t *testing.T) {
	if os.Getenv("BUDGET_LEAK_CANARY") == "1" {
		m := budgetMachine
		m.Name = ""
		m.Run(t, 2000)
		return
	}

	out, err := runMutatedTest(t, "-DCCOVER_HANDLE_LEAK", "TestBudgetLeakCanary", "BUDGET_LEAK_CANARY")
	if err == nil {
		t.Fatalf("C handle leak was not caught by budget.Ledger; output:\n%s", out)
	}
	if !strings.Contains(out, "budget:") || !strings.Contains(out, "handle") {
		t.Fatalf("unexpected failure output from budget.Ledger:\n%s", out)
	}
}
