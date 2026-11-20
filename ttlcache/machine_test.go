package ttlcache

import (
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/tmc/fuzztape"
	"github.com/tmc/fuzztape/corpus"
	"github.com/tmc/fuzztape/stats"
)

const (
	maxTicks  = 8
	maxOps    = 128
	canaryEnv = "TTL_CACHE_CANARY"
	seedDir   = "testdata/fuzz/FuzzCache"
	seedPath  = seedDir + "/refresh"
)

var (
	keyList   = []string{"a", "b", "c", "d"}
	valueList = []string{"", "x", "y", "z"}
	tickGen   = fuzztape.Duration(0, maxTicks)
)

// model keeps only the latest value and deadline for each key. It has no
// pending expirations and does not use the cache's clock or entry identities.
type model struct {
	now     uint64
	entries map[string]modelEntry
}

type modelEntry struct {
	value    string
	deadline uint64
}

func (m *model) get(key string) (string, bool) {
	e, ok := m.entries[key]
	if !ok || m.now >= e.deadline {
		return "", false
	}
	return e.value, true
}

type state struct {
	cache       cache
	model       model
	ops         int
	liveUpdates int
	emptyValues int
	last        string
}

func key(t *fuzztape.Tape) string {
	return fuzztape.Pick(t, keyList)
}

func value(t *fuzztape.Tape) string {
	return fuzztape.Pick(t, valueList)
}

func ticks(t *fuzztape.Tape) uint64 {
	return uint64(tickGen(t))
}

func (s *state) check(t *fuzztape.T, key string) {
	got, gotOK := s.cache.get(key)
	want, wantOK := s.model.get(key)
	if got != want || gotOK != wantOK {
		t.Fatalf("cache mismatch after %s at now=%d key=%q: got (%q, %t), want (%q, %t)", s.last, s.model.now, key, got, gotOK, want, wantOK)
	}
}

type putArgs struct {
	key, value string
	ttl        uint64
}

func drawPut(t *fuzztape.Tape) putArgs {
	return putArgs{key(t), value(t), ticks(t)}
}

func (a putArgs) String() string {
	return fmt.Sprintf("%q, %q, %d", a.key, a.value, a.ttl)
}

func formatTicks(n uint64) string { return strconv.FormatUint(n, 10) }

// op returns a weighted operation that records its drawn arguments, so that
// Machine.Exec reports put("a", "x", 2) rather than a bare put, and that
// remembers the call for the oracle's diagnostics.
func op[A any](name string, weight int, g fuzztape.Gen[A], render func(A) string, apply func(*fuzztape.T, *state, A)) fuzztape.Op[*state] {
	o := fuzztape.NewRecordedOp(name, g, render, func(t *fuzztape.T, s *state, v A) {
		s.last = name + "(" + render(v) + ")"
		apply(t, s, v)
	})
	o.Weight = weight
	return o
}

func machine(buggy bool) fuzztape.Machine[*state] {
	return fuzztape.Machine[*state]{
		Name:   "FuzzCache",
		MaxOps: maxOps,
		Init: func(t *fuzztape.T) *state {
			return &state{
				cache: cache{buggy: buggy},
				model: model{entries: make(map[string]modelEntry)},
			}
		},
		// Order, weights, and draw order are part of the retained tape format.
		Ops: []fuzztape.Op[*state]{
			op("put", 3, drawPut, putArgs.String, func(t *fuzztape.T, s *state, a putArgs) {
				if a.value == "" && a.ttl > 0 {
					s.emptyValues++
				}
				s.cache.put(a.key, a.value, a.ttl)
				s.model.entries[a.key] = modelEntry{a.value, s.model.now + a.ttl}
			}),
			op("update", 3, drawPut, putArgs.String, func(t *fuzztape.T, s *state, a putArgs) {
				_, want := s.model.get(a.key)
				if got := s.cache.update(a.key, a.value, a.ttl); got != want {
					t.Fatalf("update mismatch at now=%d key=%q: got %t, want %t", s.model.now, a.key, got, want)
				}
				if want {
					s.liveUpdates++
					if a.value == "" && a.ttl > 0 {
						s.emptyValues++
					}
					s.model.entries[a.key] = modelEntry{a.value, s.model.now + a.ttl}
				}
			}),
			op("get", 1, key, strconv.Quote, func(t *fuzztape.T, s *state, k string) {
				s.check(t, k)
			}),
			op("delete", 2, key, strconv.Quote, func(t *fuzztape.T, s *state, k string) {
				s.cache.delete(k)
				delete(s.model.entries, k)
			}),
			op("advance", 3, ticks, formatTicks, func(t *fuzztape.T, s *state, n uint64) {
				s.cache.advance(n)
				s.model.now += n
			}),
		},
		Check: func(t *fuzztape.T, s *state) {
			s.ops++
			if s.cache.now != s.model.now {
				t.Fatalf("clock mismatch: got %d, want %d", s.cache.now, s.model.now)
			}
			for _, ev := range s.cache.pending {
				if ev.deadline <= s.cache.now {
					t.Fatalf("unpruned expiration after %s: key=%q deadline=%d now=%d", s.last, ev.key, ev.deadline, s.cache.now)
				}
			}
			live := 0
			for _, k := range keyList {
				s.check(t, k)
				if _, ok := s.model.get(k); ok {
					live++
				}
			}
			if len(s.cache.entries) != live {
				t.Fatalf("live entry count after %s: got %d, want %d", s.last, len(s.cache.entries), live)
			}
		},
	}
}

// calls renders an execution's records as the calls it made.
func calls(records []fuzztape.Record) []string {
	out := make([]string, len(records))
	for i, r := range records {
		out[i] = r.Name + "(" + r.Args + ")"
	}
	return out
}

func TestCache(t *testing.T) {
	m := machine(false)
	var rep *stats.Report
	m.Ops, rep = stats.Wrap(m.Ops)
	var liveUpdates, emptyValues atomic.Int64
	init := m.Init
	m.Init = func(t *fuzztape.T) *state {
		s := init(t)
		t.Cleanup(func() {
			liveUpdates.Add(int64(s.liveUpdates))
			emptyValues.Add(int64(s.emptyValues))
		})
		return s
	}
	m.Run(t, 500)
	rep.Log(t)
	if missing := rep.Missing(); len(missing) > 0 {
		t.Fatalf("ops never executed: %v", missing)
	}
	if liveUpdates.Load() == 0 {
		t.Fatal("update never hit a live key")
	}
	if emptyValues.Load() == 0 {
		t.Fatal("empty-string value was never stored")
	}
}

func FuzzCache(f *testing.F) { machine(false).Fuzz(f) }

func TestCacheCorpusAudit(t *testing.T) {
	if findings := corpus.Audit(t, machine(false), seedDir); len(findings) > 0 {
		for _, f := range findings {
			t.Errorf("corpus audit: %s", f)
		}
	}
}

func refreshTape(t *testing.T) []byte {
	t.Helper()
	data, err := corpus.ReadFile(seedPath)
	if err != nil {
		t.Fatalf("read replay corpus %s: %v", seedPath, err)
	}
	return data
}

// refreshCalls is what the retained refresh seed decodes to. The first four
// calls are the bug: the expiration scheduled by put fires after update has
// replaced the entry.
var refreshCalls = []string{
	`put("a", "x", 2)`,
	`advance(1)`,
	`update("a", "y", 3)`,
	`advance(1)`,
	`get("a")`,
	`advance(1)`,
	`get("a")`,
	`advance(1)`,
	`get("a")`,
	`put("b", "z", 2)`,
	`delete("b")`,
	`get("b")`,
}

func TestCacheRefreshReplay(t *testing.T) {
	m := machine(false)
	init := m.Init
	check := m.Check
	var s *state
	m.Init = func(t *fuzztape.T) *state {
		s = init(t)
		return s
	}
	type observation struct {
		now  uint64
		a, b string
	}
	var got []observation
	m.Check = func(t *fuzztape.T, s *state) {
		check(t, s)
		a, _ := s.cache.get("a")
		b, _ := s.cache.get("b")
		got = append(got, observation{s.cache.now, a, b})
	}
	data := refreshTape(t)
	res := m.Exec(data)
	if res.Failure != nil {
		t.Fatalf("fixed cache failed the refresh seed: %s after op %d: %s", res.Failure.Phase, res.Failure.Op, res.Failure.Message)
	}
	if got := calls(res.Records); !slices.Equal(got, refreshCalls) {
		t.Fatalf("refresh seed decodes to\n\t%s\nwant\n\t%s", strings.Join(got, "\n\t"), strings.Join(refreshCalls, "\n\t"))
	}
	// The value of a after each op proves the tape exercised a live
	// refresh, both expiry boundaries, and deletion of a live key.
	wantStates := []observation{
		{0, "x", ""}, {1, "x", ""}, {1, "y", ""}, {2, "y", ""},
		{2, "y", ""}, {3, "y", ""}, {3, "y", ""}, {4, "", ""},
		{4, "", ""}, {4, "", "z"}, {4, "", ""}, {4, "", ""},
	}
	if !slices.Equal(got, wantStates) {
		t.Fatalf("replay states = %v, want %v", got, wantStates)
	}
	if s.ops != len(refreshCalls) || s.model.now != 4 {
		t.Fatalf("incomplete replay: ops=%d now=%d, want ops=%d now=4", s.ops, s.model.now, len(refreshCalls))
	}
	// A terminal split offset at the end of the input means the last op
	// decoded from real bytes, not from the zeros past the end.
	if splits := m.Splits(t, data); len(splits) != len(refreshCalls)+1 || splits[len(splits)-1] != len(data) {
		t.Fatalf("refresh seed is not exactly %d whole ops: splits=%v len=%d", len(refreshCalls), splits, len(data))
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

// shrunkRE matches the input Machine.Run logs after shrinking a failure.
var shrunkRE = regexp.MustCompile(`fuzztape: shrunk failing input to \d+ bytes: ([0-9a-f]*)`)

func TestCacheCanary(t *testing.T) {
	if os.Getenv(canaryEnv) == "discover" {
		m := machine(true)
		m.Name = "" // do not save the shrunk input to the corpus
		m.Run(t, 200)
		return
	}

	t.Run("replay", func(t *testing.T) {
		res := machine(true).Exec(refreshTape(t))
		want := refreshCalls[:4]
		if got := calls(res.Records); !slices.Equal(got, want) {
			t.Errorf("mutant replay ran %v, want %v", got, want)
		}
		f := res.Failure
		if f == nil {
			t.Fatal("mutant passed the refresh seed")
		}
		const msg = `cache mismatch after advance(1) at now=2 key="a": got ("", false), want ("y", true)`
		if f.Phase != fuzztape.Check || f.Op != 3 || f.Message != msg {
			t.Fatalf("mutant failure = %s after op %d: %s\nwant check after op 3: %s", f.Phase, f.Op, f.Message, msg)
		}
	})

	t.Run("discover", func(t *testing.T) {
		dir := t.TempDir()
		cmd := exec.Command(os.Args[0], "-test.run=^TestCacheCanary$", "-test.v", "-test.timeout=30s", "-fuzztape.seed=1")
		cmd.Dir = dir
		cmd.Env = setEnv(os.Environ(), canaryEnv, "discover")
		out, err := cmd.CombinedOutput()
		if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 1 {
			t.Fatalf("organic canary did not fail as a test: %v; output:\n%s", err, out)
		}
		if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
			t.Errorf("organic canary wrote files to %s: entries=%v err=%v", dir, entries, err)
		}
		match := shrunkRE.FindSubmatch(out)
		if match == nil {
			t.Fatalf("organic canary logged no shrunk input; output:\n%s", out)
		}
		data, err := hex.DecodeString(string(match[1]))
		if err != nil {
			t.Fatalf("decode shrunk input: %v", err)
		}
		// Replay the shrunk input here rather than trusting the child's
		// log: it must still fail the oracle, and in the minimal shape.
		res := machine(true).Exec(data)
		got := calls(res.Records)
		t.Logf("mutant discovered and shrunk to %d bytes:\n\t%s", len(data), strings.Join(got, "\n\t"))
		f := res.Failure
		if f == nil {
			t.Fatalf("shrunk input %x passes the mutant", data)
		}
		t.Logf("%s after op %d: %s", f.Phase, f.Op, f.Message)
		names := make([]string, len(res.Records))
		for i, r := range res.Records {
			names[i] = r.Name
		}
		if want := []string{"put", "put", "advance"}; !slices.Equal(names, want) {
			t.Errorf("shrunk ops = %v, want %v", names, want)
		}
		if f.Phase != fuzztape.Check || f.Op != len(res.Records)-1 || !strings.HasPrefix(f.Message, "cache mismatch after advance(") {
			t.Errorf("shrunk failure = %s after op %d: %s, want a cache mismatch checked after the final advance", f.Phase, f.Op, f.Message)
		}
	})
}
