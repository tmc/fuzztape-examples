package workqueue

import (
	"strconv"
	"testing"

	"github.com/tmc/fuzztape"
	"github.com/tmc/fuzztape/linear"
	"github.com/tmc/fuzztape/sched"
	"github.com/tmc/fuzztape/stats"
)

const (
	maxCalls = 12
	maxOps   = 64
	valueDom = 8
	seedDir  = "testdata/fuzz/FuzzWorkqueue"
)

type kind int

const (
	opEnqueue kind = iota
	opDequeue
)

type call struct {
	Kind  kind
	Value int
}

type result struct {
	Value int
	OK    bool
}

// reference stores the FIFO in logical order, independently of the ring
// indices used by queue. Clearing unused cells gives each state one
// comparable representation for linear.Check's memoized search.
type reference struct {
	Items [capacity]int
	N     int
}

func step(s reference, in call, out result) (reference, bool) {
	switch in.Kind {
	case opEnqueue:
		if s.N == capacity {
			return s, out == (result{})
		}
		if out != (result{OK: true}) {
			return s, false
		}
		s.Items[s.N] = in.Value
		s.N++
	case opDequeue:
		if s.N == 0 {
			return s, out == (result{})
		}
		if out != (result{Value: s.Items[0], OK: true}) {
			return s, false
		}
		copy(s.Items[:], s.Items[1:])
		s.N--
		s.Items[s.N] = 0
	default:
		return s, false
	}
	return s, true
}

type state struct {
	sched     *sched.Scheduler
	queue     *queue
	history   linear.History[call, result]
	started   int
	completed int
}

func (s *state) start(name string, in call) {
	s.started++
	s.sched.Go(name, func() {
		op := s.history.Start(name, in)
		var out result
		switch in.Kind {
		case opEnqueue:
			out.OK = s.queue.enqueue(in.Value)
		case opDequeue:
			out.Value, out.OK = s.queue.dequeue()
		}
		op.Done(out)
		s.completed++
	})
}

func checkQueue(t *fuzztape.T, s *state) {
	s.queue.mu.Lock()
	defer s.queue.mu.Unlock()
	if s.queue.n < 0 || s.queue.n > capacity {
		t.Fatalf("queue length %d out of [0, %d]", s.queue.n, capacity)
	}
	if s.queue.head < 0 || s.queue.head >= capacity {
		t.Fatalf("queue head %d out of [0, %d)", s.queue.head, capacity)
	}
	for offset := s.queue.n; offset < capacity; offset++ {
		slot := (s.queue.head + offset) % capacity
		if s.queue.items[slot] != 0 {
			t.Fatalf("unused slot %d (head=%d n=%d) = %d, want 0", slot, s.queue.head, s.queue.n, s.queue.items[slot])
		}
	}
}

func machine(mode mutantMode) fuzztape.Machine[*state] {
	canStart := func(s *state) bool { return s.started < maxCalls }
	enqueue := fuzztape.NewRecordedOp("enqueue", fuzztape.IntRange(0, valueDom-1), strconv.Itoa,
		func(t *fuzztape.T, s *state, v int) { s.start("enqueue", call{Kind: opEnqueue, Value: v}) })
	enqueue.When = canStart
	dequeue := fuzztape.Op[*state]{Name: "dequeue", When: canStart,
		Apply: func(t *fuzztape.T, s *state) { s.start("dequeue", call{Kind: opDequeue}) }}
	stepOp := sched.StepOp("step", func(s *state) *sched.Scheduler { return s.sched })
	stepOp.Weight = 4
	settleOp := sched.SettleOp("settle", func(s *state) *sched.Scheduler { return s.sched })

	return fuzztape.Machine[*state]{
		Name:   "FuzzWorkqueue",
		Bubble: true,
		MaxOps: maxOps,
		Init: func(t *fuzztape.T) *state {
			s := new(state)
			t.Cleanup(func() {
				if s.completed != s.started || s.history.Len() != s.started {
					t.Fatalf("workqueue: incomplete history: started %d, completed %d, recorded %d",
						s.started, s.completed, s.history.Len())
				}
				linear.Assert(t, &s.history, reference{}, step)
			})
			s.sched = sched.New(t)
			s.queue = &queue{yield: s.sched.Yield, mutant: mode}
			return s
		},
		Ops:   []fuzztape.Op[*state]{enqueue, dequeue, stepOp, settleOp},
		Check: checkQueue,
	}
}

func TestWorkqueue(t *testing.T) {
	m := machine(mutantNone)
	var rep *stats.Report
	m.Ops, rep = stats.Wrap(m.Ops)
	m.Run(t, 300)
	rep.Check(t)
}

func FuzzWorkqueue(f *testing.F) { machine(mutantNone).Fuzz(f) }
