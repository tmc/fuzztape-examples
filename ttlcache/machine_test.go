package ttlcache

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/tmc/fuzztape"
	"github.com/tmc/fuzztape/corpus"
	"github.com/tmc/fuzztape/stats"
)

const (
	numKeys   = 4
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
		// Order and weights are part of the retained tape format.
		Ops: []fuzztape.Op[*state]{
			{Name: "put", Weight: 3, Apply: func(t *fuzztape.T, s *state) {
				k, v, ttl := key(t.Tape), value(t.Tape), ticks(t.Tape)
				s.last = fmt.Sprintf("put(%q, %q, %d)", k, v, ttl)
				if v == "" && ttl > 0 {
					s.emptyValues++
				}
				s.cache.put(k, v, ttl)
				s.model.entries[k] = modelEntry{v, s.model.now + ttl}
			}},
			{Name: "update", Weight: 3, Apply: func(t *fuzztape.T, s *state) {
				k, v, ttl := key(t.Tape), value(t.Tape), ticks(t.Tape)
				s.last = fmt.Sprintf("update(%q, %q, %d)", k, v, ttl)
				_, want := s.model.get(k)
				if got := s.cache.update(k, v, ttl); got != want {
					t.Fatalf("update mismatch at now=%d key=%q: got %t, want %t", s.model.now, k, got, want)
				}
				if want {
					s.liveUpdates++
					if v == "" && ttl > 0 {
						s.emptyValues++
					}
					s.model.entries[k] = modelEntry{v, s.model.now + ttl}
				}
			}},
			{Name: "get", Weight: 1, Apply: func(t *fuzztape.T, s *state) {
				k := key(t.Tape)
				s.last = fmt.Sprintf("get(%q)", k)
				s.check(t, k)
			}},
			{Name: "delete", Weight: 2, Apply: func(t *fuzztape.T, s *state) {
				k := key(t.Tape)
				s.last = fmt.Sprintf("delete(%q)", k)
				s.cache.delete(k)
				delete(s.model.entries, k)
			}},
			{Name: "advance", Weight: 3, Apply: func(t *fuzztape.T, s *state) {
				n := ticks(t.Tape)
				s.last = fmt.Sprintf("advance(%d)", n)
				s.cache.advance(n)
				s.model.now += n
			}},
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
	if !m.Replay(t, data) {
		return
	}
	// These known nonempty values prove that the tape exercised a
	// live refresh, both expiry boundaries, and deletion of a live key.
	wantStates := []observation{
		{0, "x", ""}, {1, "x", ""}, {1, "y", ""}, {2, "y", ""},
		{2, "y", ""}, {3, "y", ""}, {3, "y", ""}, {4, "", ""},
		{4, "", ""}, {4, "", "z"}, {4, "", ""}, {4, "", ""},
	}
	if !reflect.DeepEqual(got, wantStates) {
		t.Fatalf("replay states = %v, want %v", got, wantStates)
	}
	want := []string{"put", "advance", "update", "advance", "get", "advance", "get", "advance", "get", "put", "delete", "get"}
	if s.ops != len(want) || s.model.now != 4 {
		t.Fatalf("incomplete replay: ops=%d now=%d, want ops=%d now=4", s.ops, s.model.now, len(want))
	}
	if got := m.Trace(t, data); !reflect.DeepEqual(got, want) {
		t.Fatalf("replay operations = %v, want %v", got, want)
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

func TestCacheCanary(t *testing.T) {
	switch os.Getenv(canaryEnv) {
	case "replay":
		machine(true).Replay(t, refreshTape(t))
		return
	case "discover":
		m := machine(true)
		m.Name = ""
		m.Run(t, 200)
		return
	}

	t.Run("replay", func(t *testing.T) {
		dir := t.TempDir()
		raw, err := os.ReadFile(seedPath)
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, seedPath)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, raw, 0o600); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(os.Args[0], "-test.run=^TestCacheCanary$", "-test.v", "-test.timeout=30s")
		cmd.Dir = dir
		cmd.Env = setEnv(os.Environ(), canaryEnv, "replay")
		out, err := cmd.CombinedOutput()
		if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 1 {
			t.Fatalf("canary did not fail as a test: %v; output:\n%s", err, out)
		}
		lines := strings.Split(string(out), "\n")
		for i := range lines {
			lines[i] = strings.TrimSpace(lines[i])
		}
		diagnostic := strings.Join(lines, "\n")
		for _, want := range []string{
			`cache mismatch after advance(1) at now=2 key="a": got ("", false), want ("y", true)`,
			"op sequence (4 ops):\nput\nadvance\nupdate\nadvance",
		} {
			if !strings.Contains(diagnostic, want) {
				t.Errorf("canary output missing %q; output:\n%s", want, out)
			}
		}
		t.Logf("mutant replay output (expected failure):\n%s", out)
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
		for _, want := range []string{
			"cache mismatch after advance(",
			"fuzztape: shrunk",
		} {
			if !strings.Contains(string(out), want) {
				t.Errorf("organic canary output missing %q; output:\n%s", want, out)
			}
		}
		if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
			t.Errorf("organic canary wrote files to %s: entries=%v err=%v", dir, entries, err)
		}
		t.Logf("mutant discovery output (expected failure):\n%s", out)
	})
}
