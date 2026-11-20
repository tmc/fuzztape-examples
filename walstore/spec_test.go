package walstore_test

import (
	_ "embed"
	"sync"
	"testing"

	"github.com/tmc/fuzztape"
	"github.com/tmc/fuzztape/tlaplus"
)

// specMachine runs the operations of storeMachine against
// testdata/WAL.tla instead of logModel. The specification states the
// crash contract itself — after a crash the store holds the contents
// as of the last Sync plus some prefix of the records written since —
// so the test keeps no model of its own. It observes Snapshot after
// every operation, and the Trace tracks what the test cannot observe:
// what was synced, and which records are still pending.
//
// It is the same contract logModel.recover checks by searching the
// prefixes in Go. Here the search is the specification's existential
// quantifier, and a Trace that has seen every prefix ruled out fails.

//go:embed testdata/WAL.tla
var walTLA []byte

var walSpec = sync.OnceValues(func() (*tlaplus.Spec, error) {
	return tlaplus.Parse("testdata/WAL.tla", walTLA)
})

type specStore struct {
	*storeUnderTest
	tr *tlaplus.Trace
}

// step records that the store took action and checks the contents it
// now reports against the specification.
func (s *specStore) step(t *fuzztape.T, action string, args ...any) {
	if err := s.tr.Step(tlaplus.State{"kv": s.store.Snapshot()}, action, args...); err != nil {
		t.Fatalf("%v", err)
	}
}

var specMachine = fuzztape.Machine[*specStore]{
	Name:   "FuzzStoreSpec",
	Bubble: true,
	Init: func(t *fuzztape.T) *specStore {
		spec, err := walSpec()
		if err != nil {
			t.Fatalf("parse spec: %v", err)
		}
		s := newStoreUnderTest(t)
		tr, err := spec.Start("Init", tlaplus.State{"kv": s.store.Snapshot()})
		if err != nil {
			t.Fatalf("%v", err)
		}
		return &specStore{s, tr}
	},
	Ops: []fuzztape.Op[*specStore]{
		fuzztape.NewOp("put", genKeyValue, func(t *fuzztape.T, s *specStore, kv keyValue) {
			if err := s.store.Put(kv.Key, kv.Value); err != nil {
				t.Fatalf("put: %v", err)
			}
			s.step(t, "Put", kv.Key, kv.Value)
		}),
		fuzztape.NewOp("delete", genKey, func(t *fuzztape.T, s *specStore, key string) {
			if err := s.store.Delete(key); err != nil {
				t.Fatalf("delete: %v", err)
			}
			s.step(t, "Delete", key)
		}),
		fuzztape.NewOp("get", genKey, func(t *fuzztape.T, s *specStore, key string) {
			v, ok := s.store.Get(key)
			s.step(t, "Get", key, v, ok)
		}),
		fuzztape.NewOp("sync", fuzztape.Const(struct{}{}), func(t *fuzztape.T, s *specStore, _ struct{}) {
			if err := s.store.Sync(); err != nil {
				t.Fatalf("sync: %v", err)
			}
			s.step(t, "Sync")
		}),
		fuzztape.NewOp("reopen", fuzztape.Const(struct{}{}), func(t *fuzztape.T, s *specStore, _ struct{}) {
			if err := s.store.Close(); err != nil {
				t.Fatalf("close: %v", err)
			}
			s.reopen(t, "close")
			s.step(t, "Close")
		}),
		// The crash is storeMachine's: every segment with unsynced
		// bytes is cut back, not only the last, so a rollover that
		// left an older segment unsynced is exposed here too.
		fuzztape.NewOp("crash", fuzztape.Const(struct{}{}), func(t *fuzztape.T, s *specStore, _ struct{}) {
			crashVolume(t, s.vol)
			s.reopen(t, "crash")
			s.step(t, "Crash")
		}),
	},
}

func FuzzStoreSpec(f *testing.F) { specMachine.Fuzz(f) }

func TestStoreSpec(t *testing.T) { specMachine.Run(t, 2000) }
