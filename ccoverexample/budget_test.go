package ccoverexample

import (
	"fmt"
	"os"
	"slices"
	"testing"

	"github.com/tmc/fuzztape"
	"github.com/tmc/fuzztape-examples/ccoverexample/internal/ccover"
	"github.com/tmc/fuzztape/budget"
)

type handleState struct {
	ledger  budget.Ledger
	handles []uint32
}

func (s *handleState) acquire(t *fuzztape.T, flags uint8) {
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

// acquireOp draws the handle's flags with Uint8, which favors boundary
// values such as 0x00, 0x7f, 0x80 and 0xff, and records them.
func acquireOp() fuzztape.Op[*handleState] {
	op := fuzztape.NewRecordedOp("acquire", fuzztape.Uint8(),
		func(flags uint8) string { return fmt.Sprintf("0x%02x", flags) },
		func(t *fuzztape.T, s *handleState, flags uint8) { s.acquire(t, flags) })
	op.Weight = 3
	return op
}

var budgetMachine = fuzztape.Machine[*handleState]{
	Name: "FuzzHandleBudget",
	Init: func(t *fuzztape.T) *handleState {
		budget.Alloc(t, 256, 32768)
		ccover.ResetHandles()
		s := new(handleState)
		// Register Check first so it runs after the cleanup drain (LIFO).
		s.ledger.Check(t)
		t.Cleanup(func() {
			for len(s.handles) > 0 {
				s.releaseID(s.handles[len(s.handles)-1])
			}
		})
		return s
	},
	Ops: []fuzztape.Op[*handleState]{
		acquireOp(),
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

// handleSeed acquires a handle with flags 0xff and releases it, which is
// the C error path the leak mutant takes. Only acquire is enabled for the
// first selector, so IntN(3) reads 0; Uint8 reads 0x20 as 0xff; IntN(4)
// reads 2 as 3, which selects release; Pick reads 0, the only handle.
var handleSeed = []byte{0x00, 0x20, 0x02, 0x00}

func FuzzHandleBudget(f *testing.F) {
	f.Add(handleSeed)
	budgetMachine.Fuzz(f)
}

func TestHandleSeed(t *testing.T) {
	r := budgetMachine.Exec(handleSeed)
	if got, want := records(r), []string{"acquire(0xff)", "release"}; !slices.Equal(got, want) {
		t.Errorf("records = %q, want %q", got, want)
	}
	if r.Failure != nil {
		t.Errorf("failure = %+v, want none", r.Failure)
	}
}

func TestBudgetMachineBalanced(t *testing.T) {
	peak := 0
	m := budgetMachine
	m.Check = func(t *fuzztape.T, s *handleState) {
		budgetMachine.Check(t, s)
		peak = max(peak, len(s.handles))
	}
	m.Run(t, 500)
	if peak < ccover.MaxHandles {
		t.Fatalf("handle budget test reached peak=%d active handles, want %d (CCOVER_MAX_HANDLES)", peak, ccover.MaxHandles)
	}
}

// TestBudgetLeakCanary checks that budget.Ledger alone finds a C mutant
// that leaks a handle released with flags 0xff, starting from random
// inputs, and that shrinking keeps that failure. The canary drops the
// C-versus-Go count Check, which would otherwise catch the leak first
// whenever a sequence releases the handle, and stops at 8 ops so that a
// sequence cannot fill the 16-slot table, where acquire's own check would
// catch it instead.
//
// The shrunk sequence usually is the one leaking acquire(0xff), but
// shrinking does not always reach it, so the test requires only that the
// leaking acquire survives; see README.md.
func TestBudgetLeakCanary(t *testing.T) {
	if os.Getenv("BUDGET_LEAK_CANARY") == "1" {
		m := budgetMachine
		m.Check = nil
		m.MaxOps = 8
		runCanary(t, m)
		return
	}
	r := runMutantCanary(t, "-DCCOVER_HANDLE_LEAK", "TestBudgetLeakCanary", "BUDGET_LEAK_CANARY")
	got := records(r)
	t.Logf("shrunk records: %q", got)
	if !slices.Contains(got, "acquire(0xff)") {
		t.Errorf("shrunk records = %q, want the leaking acquire(0xff)", got)
	}
	if f := r.Failure; f == nil || f.Phase != fuzztape.PhaseCleanup {
		t.Errorf("shrunk failure = %+v, want budget.Ledger in Cleanup", f)
	}
}
