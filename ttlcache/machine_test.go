package ttlcache

import (
	"fmt"
	"strconv"
	"sync/atomic"
	"testing"

	"github.com/tmc/fuzztape"
	"github.com/tmc/fuzztape/stats"
)

const (
	maxTicks = 8
	maxOps   = 128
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

func key(t *fuzztape.Tape) string   { return fuzztape.Pick(t, keyList) }
func value(t *fuzztape.Tape) string { return fuzztape.Pick(t, valueList) }
func ticks(t *fuzztape.Tape) uint64 { return uint64(tickGen(t)) }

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

func drawPut(t *fuzztape.Tape) putArgs { return putArgs{key(t), value(t), ticks(t)} }
func (a putArgs) String() string       { return fmt.Sprintf("%q, %q, %d", a.key, a.value, a.ttl) }
func formatTicks(n uint64) string      { return strconv.FormatUint(n, 10) }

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
			op("get", 1, key, strconv.Quote, func(t *fuzztape.T, s *state, k string) { s.check(t, k) }),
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
	rep.Check(t)
	t.Logf("live_updates=%d empty_values=%d", liveUpdates.Load(), emptyValues.Load())
	if liveUpdates.Load() < 10 {
		t.Fatalf("live updates = %d, want >= 10", liveUpdates.Load())
	}
	if emptyValues.Load() < 10 {
		t.Fatalf("empty-string values = %d, want >= 10", emptyValues.Load())
	}
}

func FuzzCache(f *testing.F) { machine(false).Fuzz(f) }
