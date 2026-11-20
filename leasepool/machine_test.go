package leasepool

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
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

func TestLeasePoolRegression(t *testing.T) {
	for _, tt := range []struct {
		name      string
		wantTrace []string
		checkPeak bool
	}{
		{"init-error", []string{"fail_init", "open"}, false},
		{"lifecycle", []string{"fail_acquire", "open", "open", "fail_init", "open", "open", "open", "open", "close", "open", "close_stale", "close_all"}, true},
		{"pending-faults", []string{"open", "open", "open", "fail_init", "fail_acquire", "open", "close", "open", "open", "open", "close_all"}, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			data, err := corpus.ReadFile(filepath.Join("testdata", "fuzz", "FuzzLeasePool", tt.name))
			if err != nil {
				t.Fatal(err)
			}
			m := machine(false)
			init := m.Init
			var s *machineState
			m.Init = func(t *fuzztape.T) *machineState {
				s = init(t)
				return s
			}
			if !m.Replay(t, data) {
				return
			}
			if got := m.Trace(t, data); !slices.Equal(got, tt.wantTrace) {
				t.Fatalf("trace = %v, want %v", got, tt.wantTrace)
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

func TestLeasePoolCanary(t *testing.T) {
	const (
		modeEnv = "LEASEPOOL_CANARY"
		seedEnv = "LEASEPOOL_CANARY_SEED_FILE"
	)
	switch os.Getenv(modeEnv) {
	case "replay":
		data, err := corpus.ReadFile(os.Getenv(seedEnv))
		if err != nil {
			t.Fatal(err)
		}
		machine(true).Replay(t, data)
		return
	case "discover":
		m := machine(true)
		m.Name = ""
		m.Run(t, 200)
		return
	case "":
	default:
		t.Fatalf("unknown canary mode %q", os.Getenv(modeEnv))
	}

	seedPath, err := filepath.Abs(filepath.Join("testdata", "fuzz", "FuzzLeasePool", "init-error"))
	if err != nil {
		t.Fatal(err)
	}

	t.Run("replay", func(t *testing.T) {
		dir := t.TempDir()
		out := runCanaryChild(t, dir, []string{"-test.run=^TestLeasePoolCanary$", "-test.v"}, map[string]string{
			modeEnv: "replay",
			seedEnv: seedPath,
		})
		for _, want := range []string{
			"budget: resources outstanding at end of sequence: resource/0 x1",
		} {
			if !strings.Contains(out, want) {
				t.Errorf("replay canary output missing %q:\n%s", want, out)
			}
		}
		if !strings.Contains(normalizedLines(out), "op sequence (2 ops):\nfail_init\nopen") {
			t.Errorf("replay canary output missing expected 2-op sequence:\n%s", out)
		}
		if strings.Contains(out, "live-resource model") {
			t.Errorf("replay canary failed state invariant instead of budget.Ledger:\n%s", out)
		}
	})

	t.Run("discover", func(t *testing.T) {
		dir := t.TempDir()
		out := runCanaryChild(t, dir, []string{
			"-test.run=^TestLeasePoolCanary$",
			"-test.v",
			"-fuzztape.seed=1",
		}, map[string]string{
			modeEnv: "discover",
		})
		for _, want := range []string{
			"budget: resources outstanding at end of sequence: resource/0 x1",
			"fuzztape: shrunk failing input",
		} {
			if !strings.Contains(out, want) {
				t.Errorf("discover canary output missing %q:\n%s", want, out)
			}
		}
		if !strings.Contains(normalizedLines(out), "op sequence (2 ops):\nfail_init\nopen") {
			t.Errorf("discover canary did not shrink to fail_init/open:\n%s", out)
		}
		if strings.Contains(out, "live-resource model") {
			t.Errorf("discover canary failed state invariant instead of budget.Ledger:\n%s", out)
		}
		if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
			t.Fatalf("discover canary left stray files in temp dir: entries=%v err=%v", entries, err)
		}
	})
}

func runCanaryChild(t *testing.T, dir string, args []string, overrides map[string]string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], args...)
	cmd.Dir = dir
	cmd.Env = replaceEnv(os.Environ(), overrides)
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("canary timed out: %v\n%s", ctx.Err(), out)
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 {
		t.Fatalf("canary: got %v, want test failure exit 1\n%s", err, out)
	}
	return string(out)
}

func replaceEnv(env []string, overrides map[string]string) []string {
	out := make([]string, 0, len(env)+len(overrides))
	for _, entry := range env {
		key, _, _ := strings.Cut(entry, "=")
		if _, drop := overrides[key]; !drop {
			out = append(out, entry)
		}
	}
	for k, v := range overrides {
		out = append(out, k+"="+v)
	}
	return out
}

func normalizedLines(s string) string {
	lines := strings.Split(s, "\n")
	for i := range lines {
		lines[i] = strings.TrimSpace(lines[i])
	}
	return strings.Join(lines, "\n")
}
