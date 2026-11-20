package workqueue

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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
	maxCalls  = 12
	maxOps    = 64
	valueDom  = 8
	canaryEnv = "WORKQUEUE_CANARY"
	seedDir   = "testdata/fuzz/FuzzWorkqueue"
	seedPath  = seedDir + "/fifo-order"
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
		op.Done(&s.history, out)
		s.completed++
	})
	// Go initially parks on goroutine arrival. Wait here to keep the
	// parked slice in spawn order even for consecutive start operations.
	synctest.Wait()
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
	stepOp := sched.StepOp("step", func(s *state) *sched.Scheduler { return s.sched })
	stepOp.Weight = 4
	settleOp := sched.SettleOp("settle", func(s *state) *sched.Scheduler { return s.sched })
	settleOp.Weight = 1

	return fuzztape.Machine[*state]{
		Name:   "FuzzWorkqueue",
		Bubble: true,
		MaxOps: maxOps,
		Init: func(t *fuzztape.T) *state {
			s := new(state)
			// Cleanups run last first: settle every worker before
			// checking its result. Pending calls cannot prove a bug.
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
		Ops: []fuzztape.Op[*state]{
			{Name: "enqueue", Weight: 1, When: func(s *state) bool { return s.started < maxCalls },
				Apply: func(t *fuzztape.T, s *state) {
					s.start("enqueue", call{Kind: opEnqueue, Value: t.IntN(valueDom)})
				}},
			{Name: "dequeue", Weight: 1, When: func(s *state) bool { return s.started < maxCalls },
				Apply: func(t *fuzztape.T, s *state) {
					s.start("dequeue", call{Kind: opDequeue})
				}},
			stepOp,
			settleOp,
		},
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

func fifoTape(t *testing.T) []byte {
	t.Helper()
	data, err := corpus.ReadFile(seedPath)
	if err != nil {
		t.Fatalf("read FIFO seed %s: %v", seedPath, err)
	}
	return data
}

const fixedHistory = "\t[0, 1) enqueue({Kind:0 Value:1}) = {Value:0 OK:true}\n" +
	"\t[2, 4) enqueue({Kind:0 Value:2}) = {Value:0 OK:true}\n" +
	"\t[3, 5) dequeue({Kind:1 Value:0}) = {Value:1 OK:true}"

func TestWorkqueueFIFOReplay(t *testing.T) {
	m := machine(mutantNone)
	init := m.Init
	var final *state
	m.Init = func(t *fuzztape.T) *state {
		final = init(t)
		return final
	}
	if !m.Replay(t, fifoTape(t)) {
		return
	}
	if got := final.history.String(); got != fixedHistory {
		t.Fatalf("FIFO schedule changed:\n%s\nwant:\n%s", got, fixedHistory)
	}
	if got, want := final.sched.String(), "enqueue yield yield enqueue dequeue yield yield yield yield"; got != want {
		t.Fatalf("schedule = %q, want %q", got, want)
	}
}

func setEnv(env []string, key, value string) []string {
	prefix := key + "="
	out := make([]string, 0, len(env)+1)
	for _, entry := range env {
		if !strings.HasPrefix(entry, prefix) {
			out = append(out, entry)
		}
	}
	return append(out, prefix+value)
}

func TestWorkqueueCanary(t *testing.T) {
	switch os.Getenv(canaryEnv) {
	case "replay_lifo":
		machine(mutantLIFO).Replay(t, fifoTape(t))
		return
	case "discover_lifo":
		m := machine(mutantLIFO)
		m.Name = ""
		m.Run(t, 200)
		return
	case "discover_split_dequeue":
		m := machine(mutantSplitDequeue)
		m.Name = ""
		m.Run(t, 300)
		return
	}

	t.Run("replay_lifo", func(t *testing.T) {
		dir := t.TempDir()
		raw, err := os.ReadFile(seedPath)
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, seedPath)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, raw, 0o600); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestWorkqueueCanary$", "-test.v")
		cmd.Dir = dir
		cmd.Env = setEnv(os.Environ(), canaryEnv, "replay_lifo")
		out, err := cmd.CombinedOutput()
		if ctx.Err() != nil {
			t.Fatalf("canary timed out: %v\n%s", ctx.Err(), out)
		}
		if err == nil {
			t.Fatalf("FIFO bug was not detected:\n%s", out)
		}
		wants := []string{
			"linear: no sequential order explains this history",
			"fuzztape: op sequence (10 ops)",
		}
		mutantHistory := strings.Replace(fixedHistory, "{Value:1 OK:true}", "{Value:2 OK:true}", 1)
		wants = append(wants, strings.Split(mutantHistory, "\n")...)
		for _, want := range wants {
			if !strings.Contains(string(out), want) {
				t.Errorf("canary output missing %q:\n%s", want, out)
			}
		}
	})

	for _, tc := range []struct {
		name string
		env  string
	}{
		{"discover_lifo", "discover_lifo"},
		{"discover_split_dequeue", "discover_split_dequeue"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestWorkqueueCanary$", "-test.v", "-fuzztape.seed=1")
			cmd.Dir = dir
			cmd.Env = setEnv(os.Environ(), canaryEnv, tc.env)
			out, err := cmd.CombinedOutput()
			if ctx.Err() != nil {
				t.Fatalf("organic canary timed out: %v\n%s", ctx.Err(), out)
			}
			if err == nil {
				t.Fatalf("organic canary %s did not detect mutant:\n%s", tc.name, out)
			}
			for _, want := range []string{
				"linear: no sequential order explains this history",
				"fuzztape: shrunk",
			} {
				if !strings.Contains(string(out), want) {
					t.Errorf("organic canary %s missing %q:\n%s", tc.name, want, out)
				}
			}
			if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
				t.Errorf("organic canary wrote files to %s: entries=%v err=%v", dir, entries, err)
			}
			t.Logf("mutant %s discovered and shrunk:\n%s", tc.name, out)
		})
	}
}
