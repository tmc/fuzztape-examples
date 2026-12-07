package ttlcache

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/tmc/fuzztape"
	"github.com/tmc/fuzztape-examples/internal/canarytest"
	"github.com/tmc/fuzztape/corpus"
)

const (
	canaryEnv = "TTL_CACHE_CANARY"
	seedDir   = "testdata/fuzz/FuzzCache"
	seedPath  = seedDir + "/refresh"
)

func calls(records []fuzztape.Record) []string {
	out := make([]string, len(records))
	for i, r := range records {
		out[i] = r.Name + "(" + r.Args + ")"
	}
	return out
}

func TestCacheCorpusAudit(t *testing.T) {
	for _, f := range corpus.Audit(t, machine(false), seedDir) {
		t.Errorf("corpus audit: %s", f)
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
	if splits := res.Splits; len(splits) != len(refreshCalls)+1 || splits[len(splits)-1] != len(data) {
		t.Fatalf("refresh seed is not exactly %d whole ops: splits=%v len=%d", len(refreshCalls), splits, len(data))
	}
}

func TestCacheCanary(t *testing.T) {
	if os.Getenv(canaryEnv) == "discover" {
		canarytest.GuardChildDir(t, canaryEnv, "FuzzCache")
		machine(true).Run(t, 200)
		return
	}

	t.Run("replay", func(t *testing.T) {
		res := canarytest.CheckDual(t, machine(false), machine(true), refreshTape(t), fuzztape.PhaseCheck)
		want := refreshCalls[:4]
		if got := calls(res.Records); !slices.Equal(got, want) {
			t.Errorf("mutant replay ran %v, want %v", got, want)
		}
		const msg = `cache mismatch after advance(1) at now=2 key="a": got ("", false), want ("y", true)`
		if res.Failure.Op != 3 || res.Failure.Message != msg {
			t.Fatalf("mutant failure = %s after op %d: %s\nwant check after op 3: %s",
				res.Failure.Phase, res.Failure.Op, res.Failure.Message, msg)
		}
	})

	t.Run("discover", func(t *testing.T) {
		data := canarytest.Discover(t, canaryEnv, "discover", "TestCacheCanary", "FuzzCache", "-fuzztape.seed=1")
		res := canarytest.CheckDual(t, machine(false), machine(true), data, fuzztape.PhaseCheck)
		ops := canarytest.OpNames(res)
		t.Logf("mutant discovered and shrunk to %d bytes:\n\t%s", len(data), strings.Join(calls(res.Records), "\n\t"))
		if !canarytest.HasShape(ops, []string{"put", "put|update", "advance"}, true) {
			t.Errorf("shrunk ops %v lack shape [put, put|update, advance]", ops)
		}
		if res.Failure.Op != len(res.Records)-1 || !strings.HasPrefix(res.Failure.Message, "cache mismatch after advance(") {
			t.Errorf("shrunk failure = %s after op %d: %s, want cache mismatch after final advance",
				res.Failure.Phase, res.Failure.Op, res.Failure.Message)
		}
	})
}
