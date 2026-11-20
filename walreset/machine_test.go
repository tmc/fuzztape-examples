package walreset

import (
	"context"
	"fmt"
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
	"github.com/tmc/fuzztape/sched"
	"github.com/tmc/fuzztape/stats"
)

// maxParked caps concurrently scheduled goroutines without forcing a
// fixed call sequence, so sched explores multi-generation schedules,
// overlapping writes, and overlapping checkpoints organically.
const maxParked = 4

const seedDir = "testdata/fuzz/FuzzWALReset"

// A snapshot is the part of a store the oracle checks.
type snapshot struct {
	generation int
	wal        []frame
	backfill   int
	db         [numPages]int
}

func (st *store) snapshot() snapshot {
	return snapshot{st.generation, slices.Clone(st.wal), st.backfill, st.db}
}

func (s snapshot) String() string {
	return fmt.Sprintf("generation=%d wal=%v backfill=%d db=%v", s.generation, s.wal, s.backfill, s.db)
}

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

	// violation is the store as it was when checkState first failed.
	// The schedule keeps running after a failure, so the final store
	// is not the one that broke the invariant.
	violation *snapshot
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
		snap := st.snapshot()
		s.violation = &snap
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
	checkpoint := fuzztape.Op[*machineState]{Name: "checkpoint", When: canSpawn,
		Apply: func(t *fuzztape.T, s *machineState) { s.sched.Go("checkpoint", s.store.checkpoint) }}
	write := fuzztape.NewRecordedOp("write", fuzztape.IntRange(0, numPages-1), strconv.Itoa,
		func(t *fuzztape.T, s *machineState, page int) { s.sched.Go("write", func() { s.store.write(page) }) })
	write.When = canSpawn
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
			// and catches races that trigger during teardown. The
			// drain releases goroutines in spawn order.
			t.Cleanup(func() {
				if s.violation != nil {
					return
				}
				const maxDrainSteps = 1000
				drain := func(what string) {
					for n := 0; s.sched.Step(); n++ {
						checkState(t, s)
						if n >= maxDrainSteps {
							t.Fatalf("walreset: %s did not settle after %d steps", what, maxDrainSteps)
						}
					}
				}
				drain("schedule")
				// Run one quiescent checkpoint to prove checkpoint
				// makes progress (catching no-op checkpoints).
				s.sched.Go("final-checkpoint", s.store.checkpoint)
				drain("final checkpoint")
				if s.store.backfill != len(s.store.wal) {
					t.Fatalf("quiescent checkpoint left backfill=%d, want %d in generation %d",
						s.store.backfill, len(s.store.wal), s.store.generation)
				}
			})
			return s
		},
		Ops:   []fuzztape.Op[*machineState]{checkpoint, write, stepOp},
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

// execState runs data against m and returns the result and the final
// state. Machine.Exec creates no synctest bubble, and sched needs one,
// so execState supplies it; the bubble's exit check then also catches a
// goroutine left blocked.
func execState(t *testing.T, m fuzztape.Machine[*machineState], data []byte) (r fuzztape.Result, s *machineState) {
	t.Helper()
	init := m.Init
	m.Init = func(t *fuzztape.T) *machineState {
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

// checkLostFrame checks that the buggy model failed in phase with the
// WAL-index claiming frames of the reset WAL that never reached db.
func checkLostFrame(t *testing.T, r fuzztape.Result, s *machineState, phase fuzztape.Phase, want snapshot) {
	t.Helper()
	if r.Failure == nil || r.Failure.Phase != phase {
		t.Fatalf("failure = %+v, want a %s failure", r.Failure, phase)
	}
	if s.violation == nil {
		t.Fatalf("failed without an invariant violation: %s", r.Failure.Message)
	}
	if got := *s.violation; got.String() != want.String() {
		t.Errorf("store at violation: %v\nwant: %v", got, want)
	}
}

// TestWALResetSeeds pins what each committed seed decodes to: its op
// sequence and schedule, and the store each model ends in. A seed's
// schedule is exact because Step indexes goroutines in spawn order.
func TestWALResetSeeds(t *testing.T) {
	for _, tt := range []struct {
		name     string
		ops      []string
		schedule string
		fixed    snapshot
		// violation, if set, is the store at which the buggy model
		// fails the seed. Otherwise the buggy model must pass it too.
		violation *snapshot
	}{
		{
			// SQLite's steps 2 to 4: a checkpoint starts after a
			// complete one, a writer resets the WAL, and the
			// checkpoint resumes on its stale view.
			name:      "reset-race",
			ops:       []string{"write(0)", "checkpoint", "step"},
			schedule:  "checkpoint write yield yield final-checkpoint yield",
			fixed:     snapshot{generation: 2, wal: []frame{{0, 2}}, backfill: 1, db: [numPages]int{2}},
			violation: &snapshot{generation: 2, wal: []frame{{0, 2}}, backfill: 1, db: [numPages]int{1}},
		},
		{
			// Two checkpoints in one generation: the slower one
			// resumes after the faster one has copied a newer frame
			// of the same page, and must not regress backfill or
			// overwrite db[0]. The planted bug does not touch this
			// path.
			name: "same-generation-overlap",
			ops: []string{"write(0)", "step", "step", "checkpoint", "step", "write(0)", "step", "step",
				"checkpoint", "step", "step", "step"},
			schedule: "write yield checkpoint write yield checkpoint yield yield final-checkpoint yield",
			fixed:    snapshot{generation: 2, wal: []frame{{0, 2}, {0, 3}}, backfill: 2, db: [numPages]int{3}},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			data, err := corpus.ReadFile(filepath.Join(seedDir, tt.name))
			if err != nil {
				t.Fatal(err)
			}
			r, s := execState(t, machine(false), data)
			if r.Failure != nil {
				t.Fatalf("fixed model failed in %s: %s", r.Failure.Phase, r.Failure.Message)
			}
			if got := ops(r); !slices.Equal(got, tt.ops) {
				t.Errorf("ops = %q, want %q", got, tt.ops)
			}
			if got := s.sched.String(); got != tt.schedule {
				t.Errorf("schedule = %q, want %q", got, tt.schedule)
			}
			if got := s.store.snapshot(); got.String() != tt.fixed.String() {
				t.Errorf("fixed store: %v\nwant: %v", got, tt.fixed)
			}

			r, s = execState(t, machine(true), data)
			if tt.violation == nil {
				if r.Failure != nil {
					t.Fatalf("buggy model failed in %s: %s", r.Failure.Phase, r.Failure.Message)
				}
				return
			}
			checkLostFrame(t, r, s, fuzztape.Cleanup, *tt.violation)
		})
	}
}

const (
	canaryEnv = "WALRESET_CANARY"
	// canaryTarget is the corpus name the canary child saves its shrunk
	// input under, inside its own temporary directory.
	canaryTarget = "canary"
)

// TestWALResetCanary is the negative control: it checks that the
// scheduler and the database-contents oracle find the WAL-reset race
// in the buggy model from random inputs and shrink it to a pinned
// failing sequence. The random cases are pinned with
// -fuzztape.seed=1, and spawn-order scheduling makes the schedules
// they decode to reproduce, so the shrunk input is the same on every
// run.
//
// Machine.Run runs in a child process, because a failing run is the
// expected result, and in a temporary directory, because Run saves the
// shrunk input under testdata/fuzz. The parent reads that file back and
// replays it here.
func TestWALResetCanary(t *testing.T) {
	if os.Getenv(canaryEnv) == "1" {
		m := machine(true)
		m.Name = canaryTarget
		m.Run(t, 1000)
		return
	}
	r, s := execState(t, machine(true), discover(t))
	wantOps := []string{"checkpoint", "write(0)", "checkpoint", "step", "write(1)", "step", "step", "step", "step"}
	if got := ops(r); !slices.Equal(got, wantOps) {
		t.Errorf("shrunk ops = %q, want %q", got, wantOps)
	}
	checkLostFrame(t, r, s, fuzztape.Check,
		snapshot{generation: 2, wal: []frame{{1, 2}}, backfill: 1, db: [numPages]int{1}})
}

// discover runs the canary in a child process and returns the shrunk
// failing input it saved. The child's working directory is a fresh
// t.TempDir, and the only file it may leave there is that input.
func discover(t *testing.T) []byte {
	t.Helper()
	dir := t.TempDir()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestWALResetCanary$", "-fuzztape.seed=1")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), canaryEnv+"=1")
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("canary timed out:\n%s", out)
	}
	if err == nil {
		t.Fatalf("WAL-reset race not detected:\n%s", out)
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
		t.Fatalf("canary wrote %q, want one shrunk input in %s; output:\n%s", files, want, out)
	}
	data, err := corpus.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// TestWALResetStats verifies that every op applies during random runs.
func TestWALResetStats(t *testing.T) {
	m := machine(false)
	var report *stats.Report
	m.Ops, report = stats.Wrap(m.Ops)
	m.Name = ""
	m.Run(t, 300)
	report.Log(t)
	if missing := report.Missing(); len(missing) > 0 {
		t.Errorf("ops never applied in 300 cases: %v", missing)
	}
}

// TestWALResetCorpusAudit verifies that every saved seed decodes to a
// distinct, non-empty op sequence.
func TestWALResetCorpusAudit(t *testing.T) {
	seeds, err := corpus.Seeds(seedDir)
	if err != nil {
		t.Fatalf("read seeds from %s: %v", seedDir, err)
	}
	if len(seeds) == 0 {
		t.Fatalf("no seeds in %s", seedDir)
	}
	for _, f := range corpus.Audit(t, machine(false), seedDir) {
		t.Errorf("corpus audit: %s", f)
	}
}
