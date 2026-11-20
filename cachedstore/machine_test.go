package cachedstore

import (
	"context"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"testing/synctest"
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

// Each generator draws one call: the key, then for a put the value.
var (
	genPut    fuzztape.Gen[call] = func(t *fuzztape.Tape) call { return call{Kind: opPut, Key: genKey(t), Value: genValue(t)} }
	genDelete fuzztape.Gen[call] = func(t *fuzztape.Tape) call { return call{Kind: opDelete, Key: genKey(t)} }
	genGet    fuzztape.Gen[call] = func(t *fuzztape.Tape) call { return call{Kind: opGet, Key: genKey(t)} }
)

// args renders a call's arguments for its op's Record.
func args(c call) string {
	if c.Kind == opPut {
		return fmt.Sprintf("%s, %q", key(c.Key), c.Value)
	}
	return key(c.Key)
}

func machine(racy bool) fuzztape.Machine[*state] {
	return machineWith(racy, true)
}

func machineWith(racy, checkWAL bool) fuzztape.Machine[*state] {
	// spawn returns an op that draws a call with g and runs it on a
	// scheduled goroutine, while fewer than maxParked are waiting.
	spawn := func(name string, weight int, g fuzztape.Gen[call], run func(*fuzztape.T, *state, call)) fuzztape.Op[*state] {
		op := fuzztape.NewRecordedOp(name, g, args, func(t *fuzztape.T, s *state, c call) {
			s.sched.Go(name, func() { run(t, s, c) })
		})
		op.Weight = weight
		op.When = func(s *state) bool { return s.sched.Parked() < maxParked }
		return op
	}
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
			spawn("put", 2, genPut, func(t *fuzztape.T, s *state, c call) { s.put(t, c) }),
			spawn("delete", 1, genDelete, func(t *fuzztape.T, s *state, c call) { s.delete(t, c) }),
			spawn("get", 2, genGet, func(t *fuzztape.T, s *state, c call) { s.get(c) }),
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

const seedDir = "testdata/fuzz/FuzzCachedStore"

// execState runs data against m and returns the result and the final
// state. Machine.Exec creates no synctest bubble, and sched needs one,
// so execState supplies it; the bubble's exit check then also catches a
// goroutine left blocked.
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

// checkRacyFails checks that the racy store failed only through the
// linearizability check, with history wantHistory.
func checkRacyFails(t *testing.T, r fuzztape.Result, s *state, wantHistory string) {
	t.Helper()
	if r.Failure == nil || r.Failure.Phase != fuzztape.Cleanup {
		t.Fatalf("failure = %+v, want a cleanup failure", r.Failure)
	}
	if _, ok := linear.Check(s.history, [numKeys]cell{}, step); ok {
		t.Errorf("history is linearizable:\n%s", s.history)
	}
	if got := s.history.String(); got != wantHistory {
		t.Errorf("history:\n%s\nwant:\n%s", got, wantHistory)
	}
}

// TestCachedStoreStalePublish pins the stale-publish seed: an exact
// schedule under which the racy store publishes an older snapshot over
// a newer one. The fixed store must return the value put(b) wrote; the
// racy store must fail with get(b) missing it.
func TestCachedStoreStalePublish(t *testing.T) {
	data, err := corpus.ReadFile(filepath.Join(seedDir, "stale-publish"))
	if err != nil {
		t.Fatal(err)
	}
	wantOps := []string{`put(b, "x")`, `put(a, "x")`, "step", "step", "settle", "get(b)"}
	const schedule = "put yield put yield yield yield get yield"

	r, s := execState(t, machine(false), data)
	if r.Failure != nil {
		t.Fatalf("fixed store failed in %s: %s", r.Failure.Phase, r.Failure.Message)
	}
	if got := ops(r); !slices.Equal(got, wantOps) {
		t.Errorf("ops = %q, want %q", got, wantOps)
	}
	if got := s.sched.String(); got != schedule {
		t.Errorf("schedule = %q, want %q", got, schedule)
	}
	if got, want := s.history.String(), "\t[0, 3) put({Kind:1 Key:0 Value:x}) = {Value: OK:false}\n"+
		"\t[1, 2) put({Kind:1 Key:1 Value:x}) = {Value: OK:false}\n"+
		"\t[4, 5) get({Kind:0 Key:1 Value:}) = {Value:x OK:true}"; got != want {
		t.Errorf("history:\n%s\nwant:\n%s", got, want)
	}

	r, s = execState(t, machineWith(true, false), data)
	checkRacyFails(t, r, s, "\t[0, 3) put({Kind:1 Key:0 Value:x}) = {Value: OK:false}\n"+
		"\t[1, 2) put({Kind:1 Key:1 Value:x}) = {Value: OK:false}\n"+
		"\t[4, 5) get({Kind:0 Key:1 Value:}) = {Value: OK:false}")
	if got := s.sched.String(); got != schedule {
		t.Errorf("racy schedule = %q, want %q", got, schedule)
	}
}

const (
	canaryEnv = "CACHEDSTORE_CANARY"
	// canaryTarget is the corpus name the canary child saves its shrunk
	// input under, inside its own temporary directory.
	canaryTarget = "canary"
)

// TestCachedStoreCanary is the negative control: it checks that the
// scheduler and the linearizability check find the stale-publication
// race from random inputs, with the white-box WAL comparisons turned
// off, and shrink it to a pinned failing sequence. The random cases
// are pinned with -fuzztape.seed=1, and spawn-order scheduling makes
// the schedules they decode to reproduce, so the shrunk input is the
// same on every run.
//
// Machine.Run runs in a child process, because a failing run is the
// expected result, and in a temporary directory, because Run saves the
// shrunk input under testdata/fuzz. The parent reads that file back and
// replays it here.
func TestCachedStoreCanary(t *testing.T) {
	if os.Getenv(canaryEnv) == "1" {
		m := machineWith(true, false)
		m.Name = canaryTarget
		m.Run(t, 2000)
		return
	}
	r, s := execState(t, machineWith(true, false), discover(t))
	wantOps := []string{`put(a, "")`, "step", "step", "delete(d)", "step", "step", "step",
		`put(c, "")`, "step", "step", "step", "step", "get(c)"}
	if got := ops(r); !slices.Equal(got, wantOps) {
		t.Errorf("shrunk ops = %q, want %q", got, wantOps)
	}
	checkRacyFails(t, r, s, "\t[0, 1) put({Kind:1 Key:0 Value:}) = {Value: OK:false}\n"+
		"\t[2, 5) delete({Kind:2 Key:3 Value:}) = {Value: OK:false}\n"+
		"\t[3, 4) put({Kind:1 Key:2 Value:}) = {Value: OK:false}\n"+
		"\t[6, 7) get({Kind:0 Key:2 Value:}) = {Value: OK:false}")
}

// discover runs the canary in a child process and returns the shrunk
// failing input it saved. The child's working directory is a fresh
// t.TempDir, and the only file it may leave there is that input.
func discover(t *testing.T) []byte {
	t.Helper()
	dir := t.TempDir()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestCachedStoreCanary$", "-fuzztape.seed=1")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), canaryEnv+"=1")
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("canary timed out:\n%s", out)
	}
	if err == nil {
		t.Fatalf("publication race not detected:\n%s", out)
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

// TestCachedStoreStats checks that every op in the machine applies
// during random runs.
func TestCachedStoreStats(t *testing.T) {
	m := machine(false)
	var report *stats.Report
	m.Ops, report = stats.Wrap(m.Ops)
	m.Name = ""
	m.Run(t, 500)
	report.Log(t)
	if missing := report.Missing(); len(missing) > 0 {
		t.Errorf("ops never applied in 500 cases: %v", missing)
	}
}

// TestCachedStoreCorpusAudit verifies that every saved seed decodes to
// a distinct, non-empty op sequence.
func TestCachedStoreCorpusAudit(t *testing.T) {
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
