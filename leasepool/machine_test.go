package leasepool

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/tmc/fuzztape"
	"github.com/tmc/fuzztape/budget"
	"github.com/tmc/fuzztape/corpus"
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
			ledger.Balanced(t)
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
			{
				Name:  "open",
				Apply: func(t *fuzztape.T, s *machineState) { s.open(t) },
			},
			fuzztape.OpOver("close", (*machineState).liveIndices, func(t *fuzztape.T, s *machineState, idx int) {
				s.close(t, idx)
			}),
			fuzztape.OpOver("close_stale", (*machineState).staleIndices, func(t *fuzztape.T, s *machineState, idx int) {
				s.close(t, idx)
			}),
			{
				Name: "fail_acquire",
				When: func(s *machineState) bool { return !s.failAcquire },
				Apply: func(t *fuzztape.T, s *machineState) {
					s.failAcquire, s.model.failAcquire = true, true
				},
			},
			{
				Name: "fail_init",
				When: func(s *machineState) bool { return !s.failInit },
				Apply: func(t *fuzztape.T, s *machineState) {
					s.failInit, s.model.failInit = true, true
				},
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
	rep.Log(t)
	if missing := rep.Missing(); len(missing) > 0 {
		t.Fatalf("unexercised ops: %v", missing)
	}
}

func FuzzLeasePool(f *testing.F) { machine(false).Fuzz(f) }

func TestLeasePoolCorpusAudit(t *testing.T) {
	dir := filepath.Join("testdata", "fuzz", "FuzzLeasePool")
	if findings := corpus.Audit(t, machine(false), dir); len(findings) > 0 {
		for _, f := range findings {
			t.Errorf("corpus audit: %s", f)
		}
	}
}

func readSeed(t *testing.T, name string) []byte {
	t.Helper()
	data, err := corpus.ReadFile(filepath.Join("testdata", "fuzz", "FuzzLeasePool", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// execState runs data against m and returns the result with the final state.
func execState(m fuzztape.Machine[*machineState], data []byte) (fuzztape.Result, *machineState) {
	init := m.Init
	var s *machineState
	m.Init = func(t *fuzztape.T) *machineState {
		s = init(t)
		return s
	}
	return m.Exec(data), s
}

func names(r fuzztape.Result) []string {
	var out []string
	for _, rec := range r.Records {
		out = append(out, rec.Name)
	}
	return out
}

// TestLeasePoolRegression pins what each committed seed decodes to.
// Every resource identity in the longer seeds is held at most once at a
// time, so their peaks are 1.
func TestLeasePoolRegression(t *testing.T) {
	for _, tt := range []struct {
		name      string
		wantOps   []string
		checkPeak bool
	}{
		{"init-error", []string{"fail_init", "open"}, false},
		{"lifecycle", []string{"fail_acquire", "open", "open", "fail_init", "open", "open", "open", "open", "close", "open", "close_stale", "close_all"}, true},
		{"pending-faults", []string{"open", "open", "open", "fail_init", "fail_acquire", "open", "close", "open", "open", "open", "close_all"}, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r, s := execState(machine(false), readSeed(t, tt.name))
			if r.Failure != nil {
				t.Fatalf("fixed pool failed %q: %s: %s", names(r), r.Failure.Phase, r.Failure.Message)
			}
			if got := names(r); !slices.Equal(got, tt.wantOps) {
				t.Fatalf("ops = %q, want %q", got, tt.wantOps)
			}
			if tt.checkPeak {
				for id := range poolSize {
					if peak := s.ledger.Peak(resourceName(id)); peak != 1 {
						t.Errorf("resource %d peak: got %d, want 1", id, peak)
					}
				}
			}
		})
	}
}

const canaryEnv = "LEASEPOOL_CANARY"

// TestLeasePoolCanary checks that the machine catches the planted leak:
// the init-error seed fails against the mutant, and a pinned Machine.Run
// finds and shrinks it from random inputs. Only the child process started
// by the discover subtest runs the mutant under Run; the fuzz target
// always uses the fixed pool.
func TestLeasePoolCanary(t *testing.T) {
	if os.Getenv(canaryEnv) == "discover" {
		machine(true).Run(t, 200)
		return
	}

	t.Run("replay", func(t *testing.T) {
		r := checkLeak(t, readSeed(t, "init-error"))
		if got, want := names(r), []string{"fail_init", "open"}; !slices.Equal(got, want) {
			t.Errorf("ops = %q, want %q", got, want)
		}
	})

	t.Run("discover", func(t *testing.T) {
		dir := t.TempDir()
		runCanaryChild(t, dir, "-test.run=^TestLeasePoolCanary$", "-fuzztape.seed=1")
		data := readSavedSeed(t, dir)
		r := checkLeak(t, data)
		t.Logf("shrunk to %d bytes: %q: %s", len(data), names(r), r.Failure.Message)
		if got, want := names(r), []string{"fail_init", "open"}; !slices.Equal(got, want) {
			t.Errorf("shrunk ops = %q, want %q", got, want)
		}
	})
}

// checkLeak checks that data fails the mutant the way the planted bug
// fails: the pool's own view stays consistent, so every Check passes, and
// the ledger reports resource 0 still held when the sequence ends. The
// fixed pool must pass the same input. It returns the mutant's result.
func checkLeak(t *testing.T, data []byte) fuzztape.Result {
	t.Helper()
	if r := machine(false).Exec(data); r.Failure != nil {
		t.Fatalf("fixed pool failed %q: %s", names(r), r.Failure.Message)
	}
	r, s := execState(machine(true), data)
	if r.Failure == nil {
		t.Fatalf("mutant passed: %q", names(r))
	}
	if r.Failure.Phase != fuzztape.Cleanup {
		t.Fatalf("failure in %s: %s; want the ledger's end-of-sequence check", r.Failure.Phase, r.Failure.Message)
	}
	if live, n := s.pool.live(), s.ledger.Outstanding(resourceName(0)); len(live) != 0 || n != 1 {
		t.Fatalf("at end: live = %v, resource/0 outstanding = %d; want [], 1", live, n)
	}
	return r
}

// readSavedSeed returns the input Machine.Run saved under dir, the child's
// working directory, and checks that the child wrote nothing else.
func readSavedSeed(t *testing.T, dir string) []byte {
	t.Helper()
	var files []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			files = append(files, path)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || filepath.Dir(files[0]) != filepath.Join(dir, "testdata", "fuzz", "FuzzLeasePool") {
		t.Fatalf("discover canary wrote %q, want one seed in testdata/fuzz/FuzzLeasePool", files)
	}
	data, err := corpus.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// runCanaryChild reruns this test binary in dir with canaryEnv set to
// discover and requires that it fail as a test.
func runCanaryChild(t *testing.T, dir string, args ...string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), canaryEnv+"=discover")
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("canary timed out: %v\n%s", ctx.Err(), out)
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 {
		t.Fatalf("canary: got %v, want test failure exit 1\n%s", err, out)
	}
}
