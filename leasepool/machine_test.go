package leasepool

import (
	"errors"
	"slices"
	"testing"

	"github.com/tmc/fuzztape"
	"github.com/tmc/fuzztape/budget"
	"github.com/tmc/fuzztape/stats"
)

var (
	errAcquire = errors.New("injected acquisition failure")
	errInit    = errors.New("injected initialization failure")
)

// liveModel predicts results from the operations, not from the pool's
// result or its accounting. A handle retains its identity after close.
type liveModel struct {
	live                  map[int]bool
	handles               []modelHandle
	failAcquire, failInit bool
}

type modelHandle struct {
	id   int
	open bool
}

type openPlan struct {
	id         int
	err        error
	wantEvents []string
}

func (m *liveModel) open() openPlan {
	if len(m.live) == poolSize {
		return openPlan{id: -1, err: errExhausted}
	}
	if m.failAcquire {
		m.failAcquire = false
		return openPlan{id: -1, err: errAcquire, wantEvents: []string{"acquire"}}
	}
	id := 0
	for m.live[id] {
		id++
	}
	if m.failInit {
		m.failInit = false
		return openPlan{id: id, err: errInit, wantEvents: []string{"acquire", "initialize"}}
	}
	m.live[id] = true
	m.handles = append(m.handles, modelHandle{id: id, open: true})
	return openPlan{id: id, wantEvents: []string{"acquire", "initialize"}}
}

func (m *liveModel) close(index int) {
	h := &m.handles[index]
	if h.open {
		delete(m.live, h.id)
		h.open = false
	}
}

type machineState struct {
	pool                  *pool
	ledger                *budget.Ledger
	model                 liveModel
	leases                []*lease
	failAcquire, failInit bool
}

func (s *machineState) open(t *fuzztape.T) {
	plan := s.model.open()
	var events []string
	gotInitID := -1
	acquire := func() error {
		events = append(events, "acquire")
		if s.failAcquire {
			s.failAcquire = false
			return errAcquire
		}
		return nil
	}
	initialize := func(id int) error {
		events = append(events, "initialize")
		gotInitID = id
		if s.ledger.Outstanding(resourceName(id)) < 1 {
			t.Errorf("resource %d not acquired before initialize", id)
		}
		if s.failInit {
			s.failInit = false
			return errInit
		}
		return nil
	}
	l, err := s.pool.open(acquire, initialize)
	// Retain every returned lease before an assertion can stop this op,
	// so a result mismatch cannot create a cleanup leak of its own.
	if l != nil {
		s.leases = append(s.leases, l)
	}
	if !slices.Equal(events, plan.wantEvents) {
		t.Fatalf("open callback order = %v, want %v", events, plan.wantEvents)
	}
	if slices.Contains(plan.wantEvents, "initialize") && gotInitID != plan.id {
		t.Fatalf("initialize id = %d, want %d", gotInitID, plan.id)
	}
	if !errors.Is(err, plan.err) || (l == nil) != (plan.err != nil) {
		t.Fatalf("open: lease %v, error %v; want resource %d, error %v", l, err, plan.id, plan.err)
	}
	if l != nil && l.id != plan.id {
		t.Fatalf("open: resource %d, want %d", l.id, plan.id)
	}
}

func (s *machineState) close(t *fuzztape.T, index int) {
	if err := s.leases[index].close(); err != nil {
		t.Fatalf("close handle %d: %v", index, err)
	}
	s.model.close(index)
}

func (s *machineState) liveIndices() []int {
	var out []int
	for i, h := range s.model.handles {
		if h.open {
			out = append(out, i)
		}
	}
	return out
}

func (s *machineState) staleIndices() []int {
	var out []int
	for i, h := range s.model.handles {
		if !h.open {
			out = append(out, i)
		}
	}
	return out
}

func (s *machineState) check(t *fuzztape.T) {
	var want []int
	for id := range s.model.live {
		want = append(want, id)
	}
	slices.Sort(want)
	if got := s.pool.live(); !slices.Equal(got, want) {
		t.Fatalf("live-resource model: got %v, want %v", got, want)
	}
	if s.failAcquire != s.model.failAcquire || s.failInit != s.model.failInit {
		t.Fatalf("fault consumption differs from live-resource model")
	}
}

func machine(buggy bool) fuzztape.Machine[*machineState] {
	return fuzztape.Machine[*machineState]{
		Name:   "FuzzLeasePool",
		MaxOps: 32,
		Init: func(t *fuzztape.T) *machineState {
			ledger := new(budget.Ledger)
			s := &machineState{
				pool:   newTrackedPool(ledger),
				ledger: ledger,
				model:  liveModel{live: make(map[int]bool)},
			}
			s.pool.leakOnInitError = buggy
			// Cleanups run in reverse order: close reachable leases, then
			// check the ledger. A failed open returned no lease to close.
			ledger.Check(t)
			t.Cleanup(func() {
				for _, l := range s.leases {
					if err := l.close(); err != nil {
						t.Errorf("cleanup close: %v", err)
					}
				}
			})
			return s
		},
		Ops: []fuzztape.Op[*machineState]{
			{Name: "open", Apply: func(t *fuzztape.T, s *machineState) { s.open(t) }},
			fuzztape.OpOver("close", (*machineState).liveIndices, func(t *fuzztape.T, s *machineState, idx int) {
				s.close(t, idx)
			}),
			fuzztape.OpOver("close_stale", (*machineState).staleIndices, func(t *fuzztape.T, s *machineState, idx int) {
				s.close(t, idx)
			}),
			{
				Name:  "fail_acquire",
				When:  func(s *machineState) bool { return !s.failAcquire },
				Apply: func(_ *fuzztape.T, s *machineState) { s.failAcquire, s.model.failAcquire = true, true },
			},
			{
				Name:  "fail_init",
				When:  func(s *machineState) bool { return !s.failInit },
				Apply: func(_ *fuzztape.T, s *machineState) { s.failInit, s.model.failInit = true, true },
			},
			{
				Name: "close_all",
				When: func(s *machineState) bool { return len(s.model.live) > 0 },
				Apply: func(t *fuzztape.T, s *machineState) {
					for i := range s.leases {
						s.close(t, i)
					}
				},
			},
		},
		Check: func(t *fuzztape.T, s *machineState) { s.check(t) },
	}
}

func TestLeasePool(t *testing.T) {
	m := machine(false)
	ops, rep := stats.Wrap(m.Ops)
	m.Ops = ops
	m.Run(t, 200)
	rep.Check(t)
}

func FuzzLeasePool(f *testing.F) { machine(false).Fuzz(f) }
