package cachedstore

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/tmc/ftusageexample/walstore"
	"github.com/tmc/fuzztape"
	"github.com/tmc/fuzztape/linear"
	"github.com/tmc/fuzztape/sched"
)

// The machine runs put, delete and get concurrently against one store
// and asks whether the history is linearizable: whether some sequential
// order of the calls, one that respects the order in which they
// returned, explains every value read.
//
// The reference state is an array rather than a map because
// linear.Check memoizes the search on the state, so the state type must
// be comparable and a map is not. Four keys is enough for operations to
// collide, and an array of four strings is a whole state in one
// comparable value. A larger key space would want a projection — a
// sorted string, a hash — for the same reason.

// numKeys is the size of the key space: keys "a" through "d", the same
// small set walstore's machine draws from.
const numKeys = 4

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

// step is the sequential specification. A put or a delete always
// succeeds and sets the cell; a get is legal only if it returned what
// the cell holds. An unset key reads as the empty string, which no
// value the generator draws can be.
func step(s [numKeys]string, in call, out string) ([numKeys]string, bool) {
	switch in.Kind {
	case opPut:
		s[in.Key] = in.Value
	case opDelete:
		s[in.Key] = ""
	default:
		return s, out == s[in.Key]
	}
	return s, true
}

// A state is the store under test and the history of what was called
// against it.
type state struct {
	sched   *sched.Scheduler
	history *linear.History[call, string]
	store   *store
}

func (s *state) put(c call) {
	op := s.history.Start("put", c)
	if err := s.store.put(key(c.Key), c.Value); err != nil {
		panic(err)
	}
	op.Done(s.history, "")
}

func (s *state) delete(c call) {
	op := s.history.Start("delete", c)
	if err := s.store.delete(key(c.Key)); err != nil {
		panic(err)
	}
	op.Done(s.history, "")
}

func (s *state) get(c call) {
	op := s.history.Start("get", c)
	op.Done(s.history, s.store.get(key(c.Key)))
}

// key names key i.
func key(i int) string { return string(rune('a' + i)) }

// genKey draws one of the four keys.
var genKey = fuzztape.IntRange(0, numKeys-1)

// genValue draws one of three values. They are short, so a failing
// history reads at a glance, and never empty, so a value read back is
// distinguishable from an unset key.
var genValue = fuzztape.Map(fuzztape.IntRange(0, 2), func(i int) string {
	return string(rune('x' + i))
})

func machine(racy bool) fuzztape.Machine[*state] {
	return fuzztape.Machine[*state]{
		Name:   "FuzzCachedStore",
		Bubble: true,
		MaxOps: 24, // the linearizability search is exponential in overlapping ops
		Init: func(t *fuzztape.T) *state {
			s := &state{history: new(linear.History[call, string])}
			// The check is registered before the scheduler, so that it
			// runs after the scheduler's own cleanup: fuzztape runs
			// cleanups last first, and the history is worth judging
			// once every goroutine has finished rather than while some
			// are still parked.
			t.Cleanup(func() { linear.Assert(t, s.history, [numKeys]string{}, step) })
			t.Cleanup(func() { s.store.close() })
			s.sched = sched.New(t)
			store, err := newStore(s.sched, new(walstore.MemVolume), racy)
			if err != nil {
				t.Fatalf("open: %v", err)
			}
			s.store = store
			return s
		},
		Ops: []fuzztape.Op[*state]{
			{Name: "put", Weight: 2, Apply: func(t *fuzztape.T, s *state) {
				c := call{Kind: opPut, Key: genKey(t.Tape), Value: genValue(t.Tape)}
				s.sched.Go("put", func() { s.put(c) })
			}},
			{Name: "delete", Apply: func(t *fuzztape.T, s *state) {
				c := call{Kind: opDelete, Key: genKey(t.Tape)}
				s.sched.Go("delete", func() { s.delete(c) })
			}},
			{Name: "get", Weight: 2, Apply: func(t *fuzztape.T, s *state) {
				c := call{Key: genKey(t.Tape)}
				s.sched.Go("get", func() { s.get(c) })
			}},
			sched.StepOp("step", func(s *state) *sched.Scheduler { return s.sched }),
		},
	}
}

// TestCachedStore is the negative control as much as the test: an
// honest publication must admit a sequential order for every schedule,
// or the canary below proves only that the checker rejects valid
// histories.
func TestCachedStore(t *testing.T) { machine(false).Run(t, 500) }

func FuzzCachedStore(f *testing.F) { machine(false).Fuzz(f) }

// TestCachedStoreCanary proves the schedule and the checker between
// them catch the publication bug. It runs the racy store in a child
// because the failing assertion is the intended result.
func TestCachedStoreCanary(t *testing.T) {
	if os.Getenv("FUZZTAPE_CANARY") == "1" {
		machine(true).Run(t, 500)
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

func child(t *testing.T, run string) (string, error) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run", run, "-test.v")
	cmd.Env = append(os.Environ(), "FUZZTAPE_CANARY=1")
	// The child fails on purpose, and a failing Run saves the shrunk
	// input under testdata/fuzz. Run it elsewhere so the canary does
	// not deposit a new seed in the repository every time it passes.
	cmd.Dir = t.TempDir()
	out, err := cmd.CombinedOutput()
	return string(out), err
}
