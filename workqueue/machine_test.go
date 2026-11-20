package workqueue

import (
	"context"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"testing/synctest"
	"time"

	"github.com/tmc/fuzztape"
	"github.com/tmc/fuzztape/corpus"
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

// start runs one queue call on a scheduled goroutine. The call is
// recorded as starting when the scheduler first releases it, not when
// the op spawns it, so the spawn-order drain at the end of a sequence
// runs leftover calls one after another rather than all overlapping.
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
		op.Done(&s.history, out)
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
			// Cleanups run last first: sched.New's Settle runs every
			// worker to completion before this checks the history.
			// Pending calls cannot prove a bug.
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
	rep.Log(t)
	if missing := rep.Missing(); len(missing) > 0 {
		t.Fatalf("ops never executed: %v", missing)
	}
}

func FuzzWorkqueue(f *testing.F) { machine(mutantNone).Fuzz(f) }

func TestWorkqueueCorpusAudit(t *testing.T) {
	if findings := corpus.Audit(t, machine(mutantNone), seedDir); len(findings) > 0 {
		for _, f := range findings {
			t.Errorf("corpus audit: %s", f)
		}
	}
}

// execState runs data against m and returns the result and the final
// state. Machine.Exec creates no synctest bubble, and sched needs one,
// so execState supplies it; the bubble's exit check then also catches a
// worker left blocked.
func execState(t *testing.T, m fuzztape.Machine[*state], data []byte) (r fuzztape.Result, s *state) {
	t.Helper()
	init := m.Init
	m.Init = func(t *fuzztape.T) *state {
		s = init(t)
		return s
	}
	synctest.Test(t, func(*testing.T) { r = m.Exec(data) })
	return r, s
}

// ops renders the decoded op sequence, with each op's recorded argument.
func ops(r fuzztape.Result) []string {
	var out []string
	for _, rec := range r.Records {
		if rec.Args != "" {
			out = append(out, rec.Name+"("+rec.Args+")")
		} else {
			out = append(out, rec.Name)
		}
	}
	return out
}

// checkMutantFails checks that data, which r and s came from, fails
// only through the linearizability check, with history wantHistory.
func checkMutantFails(t *testing.T, r fuzztape.Result, s *state, wantHistory string) {
	t.Helper()
	if r.Failure == nil || r.Failure.Phase != fuzztape.Cleanup {
		t.Fatalf("failure = %+v, want a cleanup failure", r.Failure)
	}
	if _, ok := linear.Check(&s.history, reference{}, step); ok {
		t.Errorf("history is linearizable:\n%s", &s.history)
	}
	if got := s.history.String(); got != wantHistory {
		t.Errorf("history:\n%s\nwant:\n%s", got, wantHistory)
	}
}

// TestWorkqueueSeeds pins what each committed seed decodes to: its op
// sequence, the schedule, and the completed history under the fixed
// queue, and the history that makes the seed's mutant fail.
func TestWorkqueueSeeds(t *testing.T) {
	for _, tt := range []struct {
		name     string
		ops      []string
		schedule string
		history  string
		mutant   mutantMode
		// mutantSchedule and mutantHistory are what the seed produces
		// against mutant, which must fail linear.Assert.
		mutantSchedule string
		mutantHistory  string
	}{
		{
			name:     "fifo-order",
			ops:      []string{"enqueue(1)", "settle", "enqueue(2)", "step", "dequeue", "step", "step", "step", "step", "step"},
			schedule: "enqueue yield yield enqueue dequeue yield yield yield yield",
			history: "\t[0, 1) enqueue({Kind:0 Value:1}) = {Value:0 OK:true}\n" +
				"\t[2, 4) enqueue({Kind:0 Value:2}) = {Value:0 OK:true}\n" +
				"\t[3, 5) dequeue({Kind:1 Value:0}) = {Value:1 OK:true}",
			mutant:         mutantLIFO,
			mutantSchedule: "enqueue yield yield enqueue dequeue yield yield yield yield",
			mutantHistory: "\t[0, 1) enqueue({Kind:0 Value:1}) = {Value:0 OK:true}\n" +
				"\t[2, 4) enqueue({Kind:0 Value:2}) = {Value:0 OK:true}\n" +
				"\t[3, 5) dequeue({Kind:1 Value:0}) = {Value:2 OK:true}",
		},
		{
			name:     "duplicate-dequeue",
			ops:      []string{"enqueue(1)", "settle", "dequeue", "dequeue", "step", "step"},
			schedule: "enqueue yield yield dequeue yield dequeue yield yield yield",
			history: "\t[0, 1) enqueue({Kind:0 Value:1}) = {Value:0 OK:true}\n" +
				"\t[2, 5) dequeue({Kind:1 Value:0}) = {Value:1 OK:true}\n" +
				"\t[3, 4) dequeue({Kind:1 Value:0}) = {Value:0 OK:false}",
			mutant:         mutantSplitDequeue,
			mutantSchedule: "enqueue yield yield dequeue yield dequeue yield yield yield yield yield",
			mutantHistory: "\t[0, 1) enqueue({Kind:0 Value:1}) = {Value:0 OK:true}\n" +
				"\t[2, 5) dequeue({Kind:1 Value:0}) = {Value:1 OK:true}\n" +
				"\t[3, 4) dequeue({Kind:1 Value:0}) = {Value:1 OK:true}",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			data, err := corpus.ReadFile(filepath.Join(seedDir, tt.name))
			if err != nil {
				t.Fatal(err)
			}
			r, s := execState(t, machine(mutantNone), data)
			if r.Failure != nil {
				t.Fatalf("fixed queue failed in %s: %s", r.Failure.Phase, r.Failure.Message)
			}
			if got := ops(r); !slices.Equal(got, tt.ops) {
				t.Errorf("ops = %q, want %q", got, tt.ops)
			}
			if got := s.sched.String(); got != tt.schedule {
				t.Errorf("schedule = %q, want %q", got, tt.schedule)
			}
			if got := s.history.String(); got != tt.history {
				t.Errorf("history:\n%s\nwant:\n%s", got, tt.history)
			}

			r, s = execState(t, machine(tt.mutant), data)
			checkMutantFails(t, r, s, tt.mutantHistory)
			if got := s.sched.String(); got != tt.mutantSchedule {
				t.Errorf("mutant schedule = %q, want %q", got, tt.mutantSchedule)
			}
		})
	}
}

const (
	canaryEnv = "WORKQUEUE_CANARY"
	// canaryTarget is the corpus name the canary child saves its shrunk
	// input under, inside its own temporary directory.
	canaryTarget = "canary"
)

// TestWorkqueueCanary checks that sched and linear find both planted
// mutants from random inputs and shrink each to a pinned failing
// sequence. The random cases are pinned with -fuzztape.seed=1, and
// v0.3.0's spawn-order Step makes every schedule they decode to
// reproduce, so the shrunk input is the same on every run.
//
// Machine.Run runs in a child process, because a failing run is the
// expected result, and in a temporary directory, because Run saves the
// shrunk input under testdata/fuzz. The parent reads that file back and
// replays it here.
func TestWorkqueueCanary(t *testing.T) {
	canaries := []struct {
		name    string
		mutant  mutantMode
		iters   int
		ops     []string
		history string
	}{
		{
			name:   "lifo",
			mutant: mutantLIFO,
			iters:  200,
			ops:    []string{"enqueue(1)", "enqueue(0)", "dequeue", "enqueue(0)"},
			history: "\t[0, 1) enqueue({Kind:0 Value:1}) = {Value:0 OK:true}\n" +
				"\t[2, 3) enqueue({Kind:0 Value:0}) = {Value:0 OK:true}\n" +
				"\t[4, 5) dequeue({Kind:1 Value:0}) = {Value:0 OK:true}\n" +
				"\t[6, 7) enqueue({Kind:0 Value:0}) = {Value:0 OK:true}",
		},
		{
			name:   "split-dequeue",
			mutant: mutantSplitDequeue,
			iters:  300,
			ops: []string{"enqueue(0)", "step", "settle", "enqueue(2)", "step", "step",
				"enqueue(5)", "step", "step", "dequeue", "step", "dequeue", "settle"},
			history: "\t[0, 1) enqueue({Kind:0 Value:0}) = {Value:0 OK:true}\n" +
				"\t[2, 4) enqueue({Kind:0 Value:2}) = {Value:0 OK:true}\n" +
				"\t[3, 6) enqueue({Kind:0 Value:5}) = {Value:0 OK:true}\n" +
				"\t[5, 9) dequeue({Kind:1 Value:0}) = {Value:0 OK:true}\n" +
				"\t[7, 8) dequeue({Kind:1 Value:0}) = {Value:0 OK:true}",
		},
	}
	if name := os.Getenv(canaryEnv); name != "" {
		for _, c := range canaries {
			if c.name == name {
				m := machine(c.mutant)
				m.Name = canaryTarget
				m.Run(t, c.iters)
				return
			}
		}
		t.Fatalf("unknown canary %q", name)
	}

	for _, c := range canaries {
		t.Run(c.name, func(t *testing.T) {
			r, s := execState(t, machine(c.mutant), discover(t, c.name))
			if got := ops(r); !slices.Equal(got, c.ops) {
				t.Errorf("shrunk ops = %q, want %q", got, c.ops)
			}
			checkMutantFails(t, r, s, c.history)
		})
	}
}

// discover runs the canary named name in a child process and returns
// the shrunk failing input it saved. The child's working directory is
// a fresh t.TempDir, and the only file it may leave there is that
// input.
func discover(t *testing.T, name string) []byte {
	t.Helper()
	dir := t.TempDir()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestWorkqueueCanary$", "-fuzztape.seed=1")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), canaryEnv+"="+name)
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("canary %s timed out:\n%s", name, out)
	}
	if err == nil {
		t.Fatalf("canary %s: mutant not detected:\n%s", name, out)
	}
	var files []string
	err = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			files = append(files, path)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(dir, "testdata", "fuzz", canaryTarget)
	if len(files) != 1 || filepath.Dir(files[0]) != want {
		t.Fatalf("canary %s wrote %q, want one shrunk input in %s; output:\n%s", name, files, want, out)
	}
	data, err := corpus.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	return data
}
