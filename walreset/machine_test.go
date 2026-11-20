package walreset

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/tmc/fuzztape"
	"github.com/tmc/fuzztape/corpus"
	"github.com/tmc/fuzztape/sched"
	"github.com/tmc/fuzztape/stats"
)

// maxParked caps concurrently scheduled goroutines without forcing a
// fixed call sequence, so sched explores multi-generation schedules,
// overlapping writes, and overlapping checkpoints organically.
const maxParked = 4

// machineState pairs the store under test with an independent oracle
// view of the committed database state before the current WAL
// generation and the last observed WAL state.
type machineState struct {
	sched *sched.Scheduler
	store *store

	baseDB       [numPages]int
	prevGen      int
	prevBackfill int
	prevWAL      []frame
	failed       bool
}

func applyFrames(base [numPages]int, frames []frame) [numPages]int {
	for _, f := range frames {
		base[f.page] = f.val
	}
	return base
}

func checkState(t *fuzztape.T, s *machineState) {
	t.Helper()
	st := s.store
	fail := func(format string, args ...any) {
		s.failed = true
		t.Fatalf(format, args...)
	}

	if st.generation < s.prevGen {
		fail("WAL generation regressed from %d to %d after schedule [%s]", s.prevGen, st.generation, s.sched)
	}
	if st.generation > s.prevGen {
		if s.prevBackfill != len(s.prevWAL) {
			fail("WAL reset from generation %d to %d with %d/%d frames backfilled after schedule [%s]",
				s.prevGen, st.generation, s.prevBackfill, len(s.prevWAL), s.sched)
		}
		s.baseDB = applyFrames(s.baseDB, s.prevWAL)
		s.prevGen = st.generation
		s.prevBackfill = 0
		s.prevWAL = nil
	} else {
		if len(st.wal) < len(s.prevWAL) || !slices.Equal(st.wal[:len(s.prevWAL)], s.prevWAL) {
			fail("WAL frames mutated within generation %d: was %v, now %v after schedule [%s]",
				st.generation, s.prevWAL, st.wal, s.sched)
		}
		if st.backfill < s.prevBackfill {
			fail("WAL-index backfill regressed from %d to %d in generation %d after schedule [%s]",
				s.prevBackfill, st.backfill, st.generation, s.sched)
		}
	}

	if st.backfill < 0 || st.backfill > len(st.wal) {
		fail("WAL-index claims %d backfilled frames in generation %d, but WAL only has %d frames after schedule [%s]",
			st.backfill, st.generation, len(st.wal), s.sched)
	}

	wantDB := applyFrames(s.baseDB, st.wal[:st.backfill])
	if st.db != wantDB {
		fail("WAL-index claims %d backfilled frames in generation %d, but DB pages %v != expected %v (wal=%v) after schedule [%s]",
			st.backfill, st.generation, st.db, wantDB, st.wal, s.sched)
	}

	s.prevBackfill = st.backfill
	s.prevWAL = slices.Clone(st.wal)
}

func machine(buggy bool) fuzztape.Machine[*machineState] {
	canSpawn := func(s *machineState) bool { return s.sched.Parked() < maxParked }
	stepOp := sched.StepOp("step", func(s *machineState) *sched.Scheduler { return s.sched })
	stepOp.Weight = 4

	return fuzztape.Machine[*machineState]{
		Name:   "FuzzWALReset",
		Bubble: true,
		MaxOps: 32,
		Stall:  15 * time.Second,
		Init: func(t *fuzztape.T) *machineState {
			s := &machineState{}
			s.sched = sched.New(t)
			s.store = newStore(s.sched, buggy)
			s.prevGen = s.store.generation
			s.prevBackfill = s.store.backfill
			s.prevWAL = slices.Clone(s.store.wal)
			// Registered after sched.New so LIFO cleanup drains the
			// remaining goroutines one step at a time before
			// sched.New's own Settle runs. Checking after every step
			// keeps the oracle in lockstep across generation resets
			// and catches races that trigger during teardown.
			t.Cleanup(func() {
				if s.failed || s.store == nil {
					return
				}
				const maxDrainSteps = 1000
				for n := 0; s.sched.Step(); n++ {
					checkState(t, s)
					if s.failed {
						return
					}
					if n >= maxDrainSteps {
						t.Fatalf("walreset: schedule did not settle after %d steps", maxDrainSteps)
					}
				}
				// Run one quiescent checkpoint to prove checkpoint
				// makes progress (catching no-op checkpoints).
				s.sched.Go("final-checkpoint", s.store.checkpoint)
				for n := 0; s.sched.Step(); n++ {
					checkState(t, s)
					if s.failed {
						return
					}
					if n >= maxDrainSteps {
						t.Fatalf("walreset: final checkpoint did not settle after %d steps", maxDrainSteps)
					}
				}
				if s.store.backfill != len(s.store.wal) {
					t.Fatalf("quiescent checkpoint left backfill=%d, want %d in generation %d",
						s.store.backfill, len(s.store.wal), s.store.generation)
				}
			})
			return s
		},
		Ops: []fuzztape.Op[*machineState]{
			{
				Name: "checkpoint",
				When: canSpawn,
				Apply: func(t *fuzztape.T, s *machineState) {
					s.sched.Go("checkpoint", s.store.checkpoint)
				},
			},
			{
				Name: "write",
				When: canSpawn,
				Apply: func(t *fuzztape.T, s *machineState) {
					page := t.IntN(numPages)
					s.sched.Go("writer", func() { s.store.write(page) })
				},
			},
			stepOp,
		},
		Check: checkState,
	}
}

// TestFixedWALResetPasses verifies the fixed checkpoint protocol: on a
// reset, a stale checkpoint discards its view rather than advancing the
// new WAL's backfill mark, overlapping same-generation checkpoints
// never regress backfill or overwrite newer pages, and a quiescent
// checkpoint copies every committed frame to the database.
func TestFixedWALResetPasses(t *testing.T) {
	machine(false).Run(t, 300)
}

func FuzzWALReset(f *testing.F) { machine(false).Fuzz(f) }

// TestWALResetSameGenerationOverlap deterministically interleaves two
// checkpoints within the same generation: C1 snapshots 1 frame and
// yields, W2 appends frame 2 on the same page, C2 checkpoints both
// frames (backfill=2, db[0]=3), and C1 resumes. C1 must neither
// regress backfill to 1 nor overwrite db[0] with frame 1.
func TestWALResetSameGenerationOverlap(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// In fuzztape's Tape.IntN, byte 0 selects index 0 and byte 1
		// selects min(1, n-1), letting this test steer each Step.
		ft := fuzztape.NewT(t, []byte{0, 0, 0, 1, 1, 1, 1, 0})
		s := machine(false).Init(ft)

		// 1. Reset to gen 2 and write frame 1 (page 0, val 2).
		s.sched.Go("w1", func() { s.store.write(0) })
		s.sched.Step() // w1 checks canReset=true, yields
		s.sched.Step() // w1 resets to gen 2, appends {0, 2}, exits
		checkState(ft, s)

		// 2. Start C1: snapshots gen 2, len=1, yields at parked[0].
		s.sched.Go("c1", s.store.checkpoint)
		s.sched.Step()
		checkState(ft, s)

		// 3. Append frame 2 (page 0, val 3) in gen 2 while C1 is parked.
		s.sched.Go("w2", func() { s.store.write(0) })
		s.sched.Step() // parked=[c1, w2]; byte 1 wakes w2
		s.sched.Step() // parked=[c1, w2]; byte 1 finishes w2
		checkState(ft, s)

		// 4. Run C2 to completion while C1 is still parked.
		s.sched.Go("c2", s.store.checkpoint)
		s.sched.Step() // parked=[c1, c2]; byte 1 wakes c2
		s.sched.Step() // parked=[c1, c2]; byte 1 finishes c2 (backfill=2, db[0]=3)
		checkState(ft, s)

		// 5. Resume stale C1; it must not regress backfill or overwrite db[0].
		s.sched.Step() // parked=[c1]; byte 0 wakes c1
		checkState(ft, s)

		if s.store.generation != 2 || s.store.backfill != 2 || s.store.db[0] != 3 {
			t.Fatalf("after stale same-gen checkpoint: gen=%d backfill=%d db=%v, want gen=2 backfill=2 db[0]=3",
				s.store.generation, s.store.backfill, s.store.db)
		}
	})
}

// TestWALResetCanary is the negative control: it proves the scheduler
// and DB-contents oracle organically discover and shrink the historical
// WAL-reset bug. It runs the vulnerable model in a child process
// because the failing invariant is the intended result.
func TestWALResetCanary(t *testing.T) {
	if os.Getenv("FUZZTAPE_CANARY") == "1" {
		m := machine(true)
		m.Name = ""
		m.Run(t, 1000)
		return
	}
	out, err := child(t, "^TestWALResetCanary$")
	if err == nil {
		t.Fatalf("WAL-reset race not found; output:\n%s", out)
	}
	for _, want := range []string{"WAL-index claims", "op sequence", "shrunk failing input"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q; output:\n%s", want, out)
		}
	}
}

// TestWALResetStats verifies that every op applies during random runs
// and that step keeps up with spawned writers and checkpoints.
func TestWALResetStats(t *testing.T) {
	m := machine(false)
	wrapped, report := stats.Wrap(m.Ops)
	m.Ops = wrapped
	m.Name = ""

	m.Run(t, 300)

	if missing := report.Missing(); len(missing) > 0 {
		t.Errorf("ops never applied in 300 cases: %v", missing)
	}
	report.Log(t)

	checkpoints, _ := opCounts(t, report, "checkpoint")
	writes, _ := opCounts(t, report, "write")
	steps, _ := opCounts(t, report, "step")
	if steps < checkpoints+writes {
		t.Errorf("step applied %d times vs %d spawns: steps are starved", steps, checkpoints+writes)
	}
}

// TestWALResetCorpusAudit verifies that every saved seed under
// testdata/fuzz/FuzzWALReset decodes to a distinct, non-empty op
// sequence.
func TestWALResetCorpusAudit(t *testing.T) {
	dir := filepath.Join("testdata", "fuzz", "FuzzWALReset")
	seeds, err := corpus.Seeds(dir)
	if err != nil {
		t.Fatalf("read seeds from %s: %v", dir, err)
	}
	if len(seeds) == 0 {
		t.Fatalf("no seeds in %s", dir)
	}
	if findings := corpus.Audit(t, machine(false), dir); len(findings) > 0 {
		for _, f := range findings {
			t.Errorf("corpus audit: %s", f)
		}
	}
}

func opCounts(t *testing.T, r *stats.Report, name string) (applied, rejected int) {
	t.Helper()
	for _, f := range strings.Fields(r.String()) {
		got, nums, ok := strings.Cut(f, ":")
		if !ok || got != name {
			continue
		}
		a, rj, ok := strings.Cut(nums, "/")
		if !ok {
			break
		}
		applied, _ = strconv.Atoi(a)
		rejected, _ = strconv.Atoi(rj)
		return applied, rejected
	}
	t.Fatalf("no counts for op %q in %q", name, r.String())
	return 0, 0
}

func child(t *testing.T, run string) (string, error) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run", run, "-test.v")
	cmd.Env = append(os.Environ(), "FUZZTAPE_CANARY=1")
	cmd.Dir = t.TempDir()
	out, err := cmd.CombinedOutput()
	return string(out), err
}
