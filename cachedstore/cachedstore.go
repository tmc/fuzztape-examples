package cachedstore

import (
	"sync"
	"sync/atomic"

	"github.com/tmc/ftusageexample/walstore"
	"github.com/tmc/fuzztape/sched"
)

// A store is a walstore.Store shared by several goroutines: the log is
// guarded by a mutex, and reads are served from a snapshot of the live
// keys published in an atomic pointer.
//
// With racy set, put publishes the snapshot one write late — it hands
// the cache the snapshot the previous put held back and holds its own
// for next time. That is the shape of a publication bug: a store that
// writes the log and the cache under the same lock, but in an order
// that lets a reader see the older of the two.
//
// Note what it is not. A read that races a concurrent write may
// legally return either value; both orders explain it. This one is
// illegal in a way no order repairs — a read called strictly after a
// put returned observes the value that put replaced, and real time
// forbids placing the read first.
type store struct {
	sched *sched.Scheduler

	mu    sync.Mutex
	log   *walstore.Store
	cache atomic.Pointer[map[string]string]

	racy bool
	held map[string]string // racy: the snapshot not yet published
}

// newStore returns a store over vol. With racy true, put publishes the
// read cache one write late.
func newStore(s *sched.Scheduler, vol walstore.Volume, racy bool) (*store, error) {
	log, err := walstore.Open(vol, nil)
	if err != nil {
		return nil, err
	}
	st := &store{sched: s, log: log, racy: racy, held: map[string]string{}}
	st.publish(log.Snapshot())
	return st, nil
}

// close releases the underlying log.
func (s *store) close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.log.Close()
}

// publish makes m the snapshot readers see. The caller holds the lock;
// the racy path swaps in the snapshot held back from the last call, so
// the cache trails the log by one mutation.
func (s *store) publish(m map[string]string) {
	if s.racy {
		m, s.held = s.held, m
	}
	s.cache.Store(&m)
}

// put sets key to value and republishes the read cache.
//
// The yield is before the lock rather than inside it: a goroutine that
// parked holding the mutex would leave the next one blocked on a lock
// the scheduler cannot release, which is a deadlock in the harness
// rather than a finding about the store.
func (s *store) put(key, value string) error {
	s.sched.Yield()
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.log.Put(key, value); err != nil {
		return err
	}
	s.publish(s.log.Snapshot())
	return nil
}

// delete removes key and republishes the read cache.
func (s *store) delete(key string) error {
	s.sched.Yield()
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.log.Delete(key); err != nil {
		return err
	}
	s.publish(s.log.Snapshot())
	return nil
}

// get returns the value of key, or "" if it is not set. It reads the
// published snapshot and never takes the lock, which is the whole
// reason the cache is there.
func (s *store) get(key string) string {
	s.sched.Yield()
	return (*s.cache.Load())[key]
}
