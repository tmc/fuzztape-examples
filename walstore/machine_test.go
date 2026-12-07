package walstore_test

import (
	"fmt"
	"maps"
	"slices"
	"testing"

	"github.com/tmc/fuzztape"
	"github.com/tmc/fuzztape-examples/walstore"
	"github.com/tmc/fuzztape/model"
)

// The machine drives a walstore.Store and a map through the same
// operations and compares them after every one. The map is the
// reference: it is obviously correct, it cannot crash, and it holds
// the answer the store is supposed to give.
//
// Crashing is the reason the reference is not just a map. A record
// written after the last Sync may or may not survive a crash, so a
// recovered store has no single correct state; it has a set of them,
// one per prefix of the unsynced mutations. See logModel.recover.

// A mutation is one logged change, kept so that a crash can be
// checked against the states its prefixes would leave.
type mutation struct {
	key   string
	value string
	del   bool
}

// apply applies the mutation to m.
func (mu mutation) apply(m map[string]string) {
	if mu.del {
		delete(m, mu.key)
		return
	}
	m[mu.key] = mu.value
}

// A logModel is the reference a walstore.Store is checked against:
// the contents every operation so far should have left, the contents
// as of the last Sync, and the mutations made since.
type logModel struct {
	live    map[string]string
	synced  map[string]string
	pending []mutation
}

func newLogModel() *logModel {
	return &logModel{live: make(map[string]string), synced: make(map[string]string)}
}

func (m *logModel) get(key string) result {
	v, ok := m.live[key]
	return result{Value: v, OK: ok}
}

func (m *logModel) put(kv keyValue) string {
	mu := mutation{key: kv.Key, value: kv.Value}
	mu.apply(m.live)
	m.pending = append(m.pending, mu)
	return ""
}

func (m *logModel) delete(key string) string {
	mu := mutation{key: key, del: true}
	mu.apply(m.live)
	m.pending = append(m.pending, mu)
	return ""
}

// sync marks everything written so far durable.
func (m *logModel) sync() string {
	m.synced, m.pending = maps.Clone(m.live), nil
	return ""
}

// recover checks got against every state a crash could legally have
// left — the last synced contents plus some prefix of the mutations
// made since — and advances the model to the one that matches.
//
// The prefix is the whole point. A crash truncates the log, so a
// record either made it in full or did not make it at all, and the
// records that made it are the ones written first. A store that comes
// back holding a record while missing the record before it has lost
// data no crash could have lost.
func (m *logModel) recover(t *fuzztape.T, got map[string]string) {
	want := maps.Clone(m.synced)
	for k := 0; k <= len(m.pending); k++ {
		if k > 0 {
			m.pending[k-1].apply(want)
		}
		if maps.Equal(got, want) {
			m.live, m.synced, m.pending = want, maps.Clone(want), nil
			return
		}
	}
	t.Fatalf("recovered contents match no prefix of the log:\n\tgot      %v\n\tdurable  %v\n\tunsynced %v",
		sorted(got), sorted(m.synced), m.pending)
}

// A keyValue is the parameter of a put.
type keyValue struct{ Key, Value string }

// A result is what a get returns, in a form the model package can
// compare.
type result struct {
	Value string
	OK    bool
}

// genKey draws from a small set of keys, so that operations collide
// often enough to reach the interesting states: overwriting a key,
// deleting one another segment still holds.
var genKey = fuzztape.Map(fuzztape.IntRange(0, 3), func(i int) string {
	return string(rune('a' + i))
})

// genKeyValue draws a key and a value. Both come off the one tape, in
// order, so the same draw drives the store and the model alike.
func genKeyValue(t *fuzztape.Tape) keyValue {
	return keyValue{Key: genKey(t), Value: fuzztape.StringASCII(3)(t)}
}

// A storeUnderTest is the volume, the open store, and the options
// both were opened with. The store is a field rather than the state
// itself because reopening replaces it.
type storeUnderTest struct {
	vol     *walstore.MemVolume
	store   *walstore.Store
	opts    walstore.Options
	lastCut int64
}

// newStoreUnderTest opens a store on an empty volume, with a segment
// size drawn from the tape. A small segment size reaches the rollover
// boundary in a handful of operations instead of a million.
func newStoreUnderTest(t *fuzztape.T) *storeUnderTest {
	s := &storeUnderTest{
		vol:  new(walstore.MemVolume),
		opts: walstore.Options{SegmentSize: int64(fuzztape.IntRange(8, 48)(t.Tape))},
	}
	store, err := walstore.Open(s.vol, &s.opts)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	s.store = store
	t.Cleanup(func() { s.store.Close() })
	return s
}

// reopen replaces the store with one opened afresh on the same
// volume, which is the only way to observe what the log actually
// holds. The event names what happened to the old store, a close or a
// crash, so that a failure to open says which one it followed.
func (s *storeUnderTest) reopen(t *fuzztape.T, event string) {
	store, err := walstore.Open(s.vol, &s.opts)
	if err != nil {
		t.Fatalf("open after %s: %v", event, err)
	}
	s.store = store
}

type pair = model.Pair[*storeUnderTest, *logModel]

var storeMachine = fuzztape.Machine[pair]{
	Name: "FuzzStore",
	// Every case runs in a synctest bubble, whose exit check reports
	// any goroutine the sequence left blocked. The store starts none
	// itself, which is exactly why this is worth turning on: it is
	// free here, and it is the assertion that would notice the day it
	// starts one — a background sync or a compactor — and does not
	// stop it. Init's store is closed by the cleanup it registers on
	// the fuzztape.T, which the bubble runs before its exit check.
	Bubble: true,
	Init: model.Init(
		newStoreUnderTest,
		func(t *fuzztape.T) *logModel { return newLogModel() },
	),
	Ops: []fuzztape.Op[pair]{
		model.Op("put", genKeyValue,
			func(_ *fuzztape.T, s *storeUnderTest, kv keyValue) string {
				return errString(s.store.Put(kv.Key, kv.Value))
			},
			func(_ *fuzztape.T, m *logModel, kv keyValue) string { return m.put(kv) }),
		model.Op("delete", genKey,
			func(_ *fuzztape.T, s *storeUnderTest, key string) string { return errString(s.store.Delete(key)) },
			func(_ *fuzztape.T, m *logModel, key string) string { return m.delete(key) }),
		model.Op("get", genKey,
			func(_ *fuzztape.T, s *storeUnderTest, key string) result {
				v, ok := s.store.Get(key)
				return result{Value: v, OK: ok}
			},
			func(_ *fuzztape.T, m *logModel, key string) result { return m.get(key) }),
		model.Op("sync", fuzztape.Const(struct{}{}),
			func(_ *fuzztape.T, s *storeUnderTest, _ struct{}) string { return errString(s.store.Sync()) },
			func(_ *fuzztape.T, m *logModel, _ struct{}) string { return m.sync() }),
		{
			// A clean close and reopen must lose nothing: Close syncs.
			Name: "reopen",
			Apply: func(t *fuzztape.T, p pair) {
				if err := p.SUT.store.Close(); err != nil {
					t.Fatalf("close: %v", err)
				}
				p.SUT.reopen(t, "close")
				p.Model.sync()
			},
		},
		// delete_live picks from the keys currently present in the
		// model, so it is enabled only when at least one key is live
		// and always logs a real tombstone over a live key.
		fuzztape.OpOver("delete_live",
			func(p pair) []string { return slices.Sorted(maps.Keys(p.Model.live)) },
			func(t *fuzztape.T, p pair, key string) {
				if err := p.SUT.store.Delete(key); err != nil {
					t.Fatalf("delete %q: %v", key, err)
				}
				p.Model.delete(key)
			},
		),
		{
			// A crash cuts every segment with unsynced bytes back to a
			// point the tape chooses in [SyncedSize, Size], optionally
			// drops empty unsynced trailing segments, and reopens the
			// store without ever having closed it.
			Name: "crash",
			Apply: func(t *fuzztape.T, p pair) {
				p.SUT.lastCut = crashVolume(t, p.SUT.vol)
				p.SUT.reopen(t, "crash")
				p.Model.recover(t, p.SUT.store.Snapshot())
			},
		},
	},
	Check: model.EqualFunc(
		(*storeUnderTest).snapshot,
		func(m *logModel) map[string]string { return m.live },
		maps.Equal,
	),
}

func (s *storeUnderTest) snapshot() map[string]string { return s.store.Snapshot() }

// crashVolume simulates power loss across every segment on vol.
// Any segment whose SyncedSize is smaller than its Size is cut to a
// tape-chosen offset in [SyncedSize, Size], and any trailing unsynced
// segments left empty may be removed. It returns the number of bytes
// discarded across all segments.
func crashVolume(t *fuzztape.T, vol *walstore.MemVolume) int64 {
	segs, err := vol.List()
	if err != nil {
		t.Fatalf("list segments: %v", err)
	}
	var cutTotal int64
	for _, name := range segs {
		lo, hi := vol.SyncedSize(name), vol.Size(name)
		if lo >= hi {
			continue
		}
		cut := lo + int64(t.IntN(int(hi-lo)+1))
		if err := vol.Crash(name, cut); err != nil {
			t.Fatalf("crash %s: %v", name, err)
		}
		cutTotal += hi - cut
	}
	for i := len(segs) - 1; i >= 0; i-- {
		name := segs[i]
		if vol.Size(name) > 0 || vol.SyncedSize(name) > 0 {
			break
		}
		if !t.Bool() {
			break
		}
		if err := vol.Remove(name); err != nil {
			t.Fatalf("remove unsynced segment %s: %v", name, err)
		}
	}
	return cutTotal
}

// errString renders an error for comparison against the model, which
// never fails.
func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// sorted renders a map in a stable order, for failure messages.
func sorted(m map[string]string) string {
	keys := slices.Sorted(maps.Keys(m))
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = fmt.Sprintf("%s=%q", k, m[k])
	}
	return "{" + fmt.Sprint(parts) + "}"
}

func FuzzStore(f *testing.F) { storeMachine.Fuzz(f) }

func TestStore(t *testing.T) { storeMachine.Run(t, 2000) }
