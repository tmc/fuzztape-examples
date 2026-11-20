package cachedstore

import (
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tmc/ftusageexample/walstore"
	"github.com/tmc/fuzztape"
	"github.com/tmc/fuzztape/corpus"
	"github.com/tmc/fuzztape/linear"
	"github.com/tmc/fuzztape/sched"
	"github.com/tmc/fuzztape/stats"
)

// The machine runs put, delete and get concurrently against one store
// and asks whether the history is linearizable: whether some sequential
// order of the calls, one that respects the order in which they
// returned, explains every value read.
//
// The reference state is an array of cells rather than a map because
// linear.Check memoizes the search on the state, so the state type must
// be comparable and a map is not. Four keys is enough for operations to
// collide, and an array of four cells is a whole state in one
// comparable value. A larger key space would want a projection — a
// sorted string, a hash — for the same reason.

// numKeys is the size of the key space: keys "a" through "d", the same
// small set walstore's machine draws from.
const numKeys = 4

// testSegmentSize forces walstore segment rollovers during short
// sequences so WAL consistency and reopen checks exercise multi-segment
// logs rather than a single 4 MiB segment.
const testSegmentSize = 64

// maxParked bounds concurrently in-flight goroutines so Wing-and-Gong
// linearizability search stays fast even on unsatisfiable histories.
const maxParked = 6

// A kind names the operation a recorded call performed.
type kind int

const (
	opGet kind = iota
	opPut
	opDelete
)

// A call is the argument of one recorded operation: which operation it
// was, the key it named, and, for a put, the value it wrote.
type call struct {
	Kind  kind
	Key   int
	Value string
}

// A result is the observable return value of an operation. Using an
// explicit OK bit lets the store distinguish a key set to "" from a
// key that is not present.
type result struct {
	Value string
	OK    bool
}

// A cell is one key's entry in the comparable reference state.
type cell struct {
	Value string
	OK    bool
}

// step is the sequential specification. A put sets the cell (including
// empty values); a delete clears it; a get is legal only if it returns
// both the stored value and presence flag.
func step(s [numKeys]cell, in call, out result) ([numKeys]cell, bool) {
	switch in.Kind {
	case opPut:
		s[in.Key] = cell{Value: in.Value, OK: true}
		return s, out == (result{})
	case opDelete:
		s[in.Key] = cell{}
		return s, out == (result{})
	default:
		want := s[in.Key]
		return s, out == result{Value: want.Value, OK: want.OK}
	}
}

// A state is the store under test and the history of what was called
// against it.
type state struct {
	sched   *sched.Scheduler
	history *linear.History[call, result]
	store   *store
}

func (s *state) put(t *fuzztape.T, c call) {
	op := s.history.Start("put", c)
	if err := s.store.put(key(c.Key), c.Value); err != nil {
		t.Errorf("put(%q, %q): %v", key(c.Key), c.Value, err)
	}
	op.Done(s.history, result{})
}

func (s *state) delete(t *fuzztape.T, c call) {
	op := s.history.Start("delete", c)
	if err := s.store.delete(key(c.Key)); err != nil {
		t.Errorf("delete(%q): %v", key(c.Key), err)
	}
	op.Done(s.history, result{})
}

func (s *state) get(c call) {
	op := s.history.Start("get", c)
	v, ok := s.store.get(key(c.Key))
	op.Done(s.history, result{Value: v, OK: ok})
}

// key names key i.
func key(i int) string { return string(rune('a' + i)) }

// genKey draws one of the four keys.
var genKey = fuzztape.IntRange(0, numKeys-1)

// values is the value alphabet, including "" to verify that empty
// values stay distinct from absent keys.
var values = []string{"", "x", "y"}

// genValue draws one of the values.
var genValue = fuzztape.Map(fuzztape.IntRange(0, len(values)-1), func(i int) string {
	return values[i]
})

func machine(racy bool) fuzztape.Machine[*state] {
	return machineWith(racy, true)
}

func machineWith(racy, checkWAL bool) fuzztape.Machine[*state] {
	canSpawn := func(s *state) bool { return s.sched.Parked() < maxParked }
	stepOp := sched.StepOp("step", func(s *state) *sched.Scheduler { return s.sched })
	stepOp.Weight = 7
	settleOp := sched.SettleOp("settle", func(s *state) *sched.Scheduler { return s.sched })

	return fuzztape.Machine[*state]{
		Name:   "FuzzCachedStore",
		Bubble: true,
		MaxOps: 20,
		Stall:  15 * time.Second,
		Init: func(t *fuzztape.T) *state {
			vol := new(walstore.MemVolume)
			opts := &walstore.Options{SegmentSize: testSegmentSize}
			s := &state{history: new(linear.History[call, result])}

			// Cleanups run last first:
			//  1. sched.New registers s.sched.Settle(), which drains every
			//     parked goroutine before any assertion inspects state.
			//  2. linear.Assert checks that the completed history admits a
			//     sequential explanation.
			//  3. When checkWAL is set, the published read cache is compared
			//     against the underlying WAL snapshot before closing.
			//  4. The store is closed (checking the error) and, when checkWAL
			//     is set, reopened from vol to confirm durable replay agrees
			//     with the last published snapshot.
			t.Cleanup(func() {
				if s.store == nil {
					return
				}
				var want map[string]string
				if checkWAL {
					want = maps.Clone(*s.store.cache.Load())
				}
				if err := s.store.close(); err != nil {
					t.Errorf("close: %v", err)
					return
				}
				if !checkWAL {
					return
				}
				reopened, err := walstore.Open(vol, opts)
				if err != nil {
					t.Errorf("reopen walstore: %v", err)
					return
				}
				got := reopened.Snapshot()
				if err := reopened.Close(); err != nil {
					t.Errorf("close reopened walstore: %v", err)
				}
				if !maps.Equal(got, want) {
					t.Errorf("reopened WAL snapshot = %v, want published cache %v", got, want)
				}
			})
			if checkWAL {
				t.Cleanup(func() {
					if s.store == nil {
						return
					}
					cacheSnap := *s.store.cache.Load()
					logSnap := s.store.log.Snapshot()
					if !maps.Equal(cacheSnap, logSnap) {
						t.Errorf("published cache = %v, want underlying WAL snapshot %v", cacheSnap, logSnap)
					}
				})
			}
			t.Cleanup(func() { linear.Assert(t, s.history, [numKeys]cell{}, step) })
			s.sched = sched.New(t)
			st, err := newStore(s.sched, vol, opts, racy)
			if err != nil {
				t.Fatalf("open: %v", err)
			}
			s.store = st
			return s
		},
		Ops: []fuzztape.Op[*state]{
			{Name: "put", Weight: 2, When: canSpawn, Apply: func(t *fuzztape.T, s *state) {
				c := call{Kind: opPut, Key: genKey(t.Tape), Value: genValue(t.Tape)}
				s.sched.Go("put", func() { s.put(t, c) })
			}},
			{Name: "delete", When: canSpawn, Apply: func(t *fuzztape.T, s *state) {
				c := call{Kind: opDelete, Key: genKey(t.Tape)}
				s.sched.Go("delete", func() { s.delete(t, c) })
			}},
			{Name: "get", Weight: 2, When: canSpawn, Apply: func(t *fuzztape.T, s *state) {
				c := call{Key: genKey(t.Tape)}
				s.sched.Go("get", func() { s.get(c) })
			}},
			stepOp,
			settleOp,
		},
	}
}

// TestCachedStore verifies that publishing the snapshot under the mutex
// produces linearizable histories and keeps the read cache consistent
// with the underlying WAL across segment rollovers and reopen.
func TestCachedStore(t *testing.T) { machine(false).Run(t, 500) }

func FuzzCachedStore(f *testing.F) { machine(false).Fuzz(f) }

// TestCachedStoreSingleThreadedRacy proves that the racy path is a
// genuine concurrency bug rather than a sequential one: without
// overlapping writers, every put, empty-value put, overwrite, delete,
// and reopen behaves identically to the fixed store.
func TestCachedStoreSingleThreadedRacy(t *testing.T) {
	vol := new(walstore.MemVolume)
	opts := &walstore.Options{SegmentSize: testSegmentSize}
	st, err := newStore(nil, vol, opts, true)
	if err != nil {
		t.Fatalf("newStore: %v", err)
	}

	assertGet := func(k, wantV string, wantOK bool) {
		t.Helper()
		if v, ok := st.get(k); v != wantV || ok != wantOK {
			t.Fatalf("get(%q) = (%q, %v), want (%q, %v)", k, v, ok, wantV, wantOK)
		}
	}

	assertGet("a", "", false)
	if err := st.put("a", ""); err != nil {
		t.Fatalf("put empty: %v", err)
	}
	assertGet("a", "", true)
	if err := st.put("a", "x"); err != nil {
		t.Fatalf("put x: %v", err)
	}
	assertGet("a", "x", true)
	if err := st.put("b", "y"); err != nil {
		t.Fatalf("put b: %v", err)
	}
	assertGet("b", "y", true)
	if err := st.delete("a"); err != nil {
		t.Fatalf("delete a: %v", err)
	}
	assertGet("a", "", false)
	assertGet("b", "y", true)

	if !maps.Equal(*st.cache.Load(), st.log.Snapshot()) {
		t.Fatalf("cache %v != log %v", *st.cache.Load(), st.log.Snapshot())
	}
	if err := st.close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	reopened, err := walstore.Open(vol, opts)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer reopened.Close()
	if got, want := reopened.Snapshot(), map[string]string{"b": "y"}; !maps.Equal(got, want) {
		t.Fatalf("reopened = %v, want %v", got, want)
	}
}

// TestCachedStoreCanary is the negative control: it proves the
// scheduler and linearizability checker organically discover and shrink
// the stale-publication race without relying on white-box WAL
// comparison. It runs the racy store in a child process because the
// failing assertion is the intended result.
func TestCachedStoreCanary(t *testing.T) {
	if os.Getenv("FUZZTAPE_CANARY") == "1" {
		// Disable checkWAL so the failure and shrink must come from
		// linear.Assert alone (black-box linearizability), and clear
		// Name so Machine.Run neither replays fixed seeds nor writes
		// mutant seeds into testdata/fuzz.
		m := machineWith(true, false)
		m.Name = ""
		m.Run(t, 2000)
		return
	}
	out, err := child(t, "^TestCachedStoreCanary$")
	if err == nil {
		t.Fatalf("publication bug not found; output:\n%s", out)
	}
	for _, want := range []string{"no sequential order explains", "op sequence", "shrunk failing input"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q; output:\n%s", want, out)
		}
	}
}

// TestCachedStoreStats checks that every op in the machine applies
// during random runs and that step is not starved by spawns.
func TestCachedStoreStats(t *testing.T) {
	m := machine(false)
	wrapped, report := stats.Wrap(m.Ops)
	m.Ops = wrapped
	m.Name = ""

	m.Run(t, 500)

	if missing := report.Missing(); len(missing) > 0 {
		t.Errorf("ops never applied in 500 cases: %v", missing)
	}
	report.Log(t)

	puts, _ := opCounts(t, report, "put")
	deletes, _ := opCounts(t, report, "delete")
	gets, _ := opCounts(t, report, "get")
	steps, _ := opCounts(t, report, "step")
	spawns := puts + deletes + gets
	if steps*3 < spawns*2 {
		t.Errorf("step applied %d times vs %d spawns: steps are starved", steps, spawns)
	}
}

// TestCachedStoreCorpusAudit verifies that every saved seed under
// testdata/fuzz/FuzzCachedStore decodes to a distinct, non-empty op
// sequence.
func TestCachedStoreCorpusAudit(t *testing.T) {
	dir := filepath.Join("testdata", "fuzz", "FuzzCachedStore")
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
