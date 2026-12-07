package leasepool

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/tmc/fuzztape"
	"github.com/tmc/fuzztape-examples/internal/canarytest"
	"github.com/tmc/fuzztape/corpus"
)

func TestLeasePoolCorpusAudit(t *testing.T) {
	dir := filepath.Join("testdata", "fuzz", "FuzzLeasePool")
	for _, f := range corpus.Audit(t, machine(false), dir) {
		t.Errorf("corpus audit: %s", f)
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
				t.Fatalf("fixed pool failed %q: %s: %s", canarytest.OpNames(r), r.Failure.Phase, r.Failure.Message)
			}
			if got := canarytest.OpNames(r); !slices.Equal(got, tt.wantOps) {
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
// the init-error seed fails against the mutant, and a Machine.Run child
// discovers and shrinks it from random inputs.
func TestLeasePoolCanary(t *testing.T) {
	if os.Getenv(canaryEnv) == "discover" {
		canarytest.GuardChildDir(t, canaryEnv, "FuzzLeasePool")
		machine(true).Run(t, 200)
		return
	}

	t.Run("replay", func(t *testing.T) {
		r := checkLeak(t, readSeed(t, "init-error"))
		if got, want := canarytest.OpNames(r), []string{"fail_init", "open"}; !slices.Equal(got, want) {
			t.Errorf("ops = %q, want %q", got, want)
		}
	})

	t.Run("discover", func(t *testing.T) {
		data := canarytest.Discover(t, canaryEnv, "discover", "TestLeasePoolCanary", "FuzzLeasePool", "-fuzztape.seed=1")
		r := checkLeak(t, data)
		ops := canarytest.OpNames(r)
		t.Logf("shrunk to %d bytes: %q: %s", len(data), ops, r.Failure.Message)
		if !canarytest.HasShape(ops, []string{"fail_init", "open"}, false) {
			t.Errorf("shrunk ops %v lack shape [fail_init, open]", ops)
		}
	})
}

func checkLeak(t *testing.T, data []byte) fuzztape.Result {
	t.Helper()
	if r := machine(false).Exec(data); r.Failure != nil {
		t.Fatalf("fixed pool failed %q: %s", canarytest.OpNames(r), r.Failure.Message)
	}
	r, s := execState(machine(true), data)
	if r.Failure == nil {
		t.Fatalf("mutant passed: %q", canarytest.OpNames(r))
	}
	if r.Failure.Phase != fuzztape.PhaseCleanup {
		t.Fatalf("failure in %s: %s; want the ledger's end-of-sequence check", r.Failure.Phase, r.Failure.Message)
	}
	if live, n := s.pool.live(), s.ledger.Outstanding(resourceName(0)); len(live) != 0 || n != 1 {
		t.Fatalf("at end: live = %v, resource/0 outstanding = %d; want [], 1", live, n)
	}
	return r
}
