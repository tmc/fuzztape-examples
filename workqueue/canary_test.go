package workqueue

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"testing/synctest"

	"github.com/tmc/fuzztape"
	"github.com/tmc/fuzztape-examples/internal/canarytest"
	"github.com/tmc/fuzztape/corpus"
	"github.com/tmc/fuzztape/linear"
)

func TestWorkqueueCorpusAudit(t *testing.T) {
	for _, f := range corpus.Audit(t, machine(mutantNone), seedDir) {
		t.Errorf("corpus audit: %s", f)
	}
}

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

func checkMutantFails(t *testing.T, r fuzztape.Result, s *state, wantHistory string) {
	t.Helper()
	if r.Failure == nil || r.Failure.Phase != fuzztape.PhaseCleanup {
		t.Fatalf("failure = %+v, want a cleanup failure", r.Failure)
	}
	if _, ok := linear.Check(&s.history, reference{}, step); ok {
		t.Errorf("history is linearizable:\n%s", &s.history)
	}
	if wantHistory != "" {
		if got := s.history.String(); got != wantHistory {
			t.Errorf("history:\n%s\nwant:\n%s", got, wantHistory)
		}
	}
}

func TestWorkqueueSeeds(t *testing.T) {
	for _, tt := range []struct {
		name           string
		ops            []string
		schedule       string
		history        string
		mutant         mutantMode
		mutantSchedule string
		mutantHistory  string
	}{
		{
			name:     "fifo-order",
			ops:      []string{"enqueue(1)", "settle", "enqueue(2)", "step", "dequeue", "step", "step", "step", "step", "step"},
			schedule: "enqueue enqueue enqueue enqueue dequeue enqueue dequeue enqueue dequeue",
			history: "\t[0, 1) enqueue({Kind:0 Value:1}) = {Value:0 OK:true}\n" +
				"\t[2, 4) enqueue({Kind:0 Value:2}) = {Value:0 OK:true}\n" +
				"\t[3, 5) dequeue({Kind:1 Value:0}) = {Value:1 OK:true}",
			mutant:         mutantLIFO,
			mutantSchedule: "enqueue enqueue enqueue enqueue dequeue enqueue dequeue enqueue dequeue",
			mutantHistory: "\t[0, 1) enqueue({Kind:0 Value:1}) = {Value:0 OK:true}\n" +
				"\t[2, 4) enqueue({Kind:0 Value:2}) = {Value:0 OK:true}\n" +
				"\t[3, 5) dequeue({Kind:1 Value:0}) = {Value:2 OK:true}",
		},
		{
			name:     "duplicate-dequeue",
			ops:      []string{"enqueue(1)", "settle", "dequeue", "dequeue", "step", "step"},
			schedule: "enqueue enqueue enqueue dequeue dequeue dequeue dequeue dequeue dequeue",
			history: "\t[0, 1) enqueue({Kind:0 Value:1}) = {Value:0 OK:true}\n" +
				"\t[2, 5) dequeue({Kind:1 Value:0}) = {Value:1 OK:true}\n" +
				"\t[3, 4) dequeue({Kind:1 Value:0}) = {Value:0 OK:false}",
			mutant:         mutantSplitDequeue,
			mutantSchedule: "enqueue enqueue enqueue dequeue dequeue dequeue dequeue dequeue dequeue dequeue dequeue",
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
	canaryEnv    = "WORKQUEUE_CANARY"
	canaryTarget = "canary"
)

// TestWorkqueueCanary checks that sched and linear find both planted
// mutants from random inputs and shrink each to a failing sequence that
// passes on the fixed queue.
func TestWorkqueueCanary(t *testing.T) {
	canaries := []struct {
		name   string
		mutant mutantMode
		iters  int
		shape  []string
	}{
		{
			name:   "lifo",
			mutant: mutantLIFO,
			iters:  200,
			shape:  []string{"enqueue", "enqueue", "dequeue"},
		},
		{
			name:   "split-dequeue",
			mutant: mutantSplitDequeue,
			iters:  300,
			shape:  []string{"enqueue", "dequeue", "dequeue"},
		},
	}
	if name := os.Getenv(canaryEnv); name != "" {
		canarytest.GuardChildDir(t, canaryEnv, "FuzzWorkqueue")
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
			data := canarytest.Discover(t, canaryEnv, c.name, "TestWorkqueueCanary", canaryTarget, "-fuzztape.seed=1")
			if r, _ := execState(t, machine(mutantNone), data); r.Failure != nil {
				t.Fatalf("fixed queue failed shrunk canary %q in %s: %s", ops(r), r.Failure.Phase, r.Failure.Message)
			}
			r, s := execState(t, machine(c.mutant), data)
			opNames := canarytest.OpNames(r)
			t.Logf("shrunk to %d bytes, %d ops: %q", len(data), len(opNames), ops(r))
			checkMutantFails(t, r, s, "")
			if !canarytest.HasShape(opNames, c.shape, false) {
				t.Errorf("shrunk ops %v lack shape %v", opNames, c.shape)
			}
		})
	}
}
