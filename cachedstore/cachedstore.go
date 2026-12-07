package cachedstore

import (
	"sync"
	"sync/atomic"

	"github.com/tmc/fuzztape-examples/walstore"
	"github.com/tmc/fuzztape/sched"
)

// A store is a walstore.Store shared by several goroutines: the log is
// guarded by a mutex, and reads are served from a snapshot of the live
// keys published in an atomic pointer.
//
// With racy set, put and delete release the mutex after taking the
// snapshot and yield before storing it into cache. Single-threaded
// callers never observe a stale value, because each write publishes its
// own snapshot before returning. Under concurrency, however, a slower
// writer can resume after a faster writer has committed and returned,
// overwriting cache with an older snapshot that omits the faster
// writer's update. A subsequent read that begins strictly after the
// faster write returned then misses that update, violating
// linearizability.
type store struct {
	sched *sched.Scheduler

	mu    sync.Mutex
	log   *walstore.Store
	cache atomic.Pointer[map[string]string]

	racy bool
}

// newStore returns a store over vol. If s is nil, scheduling yields are
// no-ops (useful for single-threaded tests). With racy true, writes
// publish the read cache after releasing the mutex.
func newStore(s *sched.Scheduler, vol walstore.Volume, opts *walstore.Options, racy bool) (*store, error) {
	log, err := walstore.Open(vol, opts)
	if err != nil {
		return nil, err
	}
	st := &store{sched: s, log: log, racy: racy}
	snap := log.Snapshot()
	st.cache.Store(&snap)
	return st, nil
}

// close releases the underlying log.
func (s *store) close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.log.Close()
}

func (s *store) yield() {
	if s.sched != nil {
		s.sched.Yield()
	}
}

// mutate runs fn under the mutex and publishes the updated snapshot.
//
// Yields happen only outside the mutex: a goroutine parked while
// holding s.mu would block the next writer on a lock the scheduler
// cannot release, which is a harness deadlock rather than a store bug.
//
// Both paths yield before taking s.mu and after releasing it. On the
// fixed path, cache.Store runs under s.mu before the post-unlock yield,
// so snapshots are published strictly in log order. On the racy path,
// cache.Store runs after the post-unlock yield, letting two concurrent
// writers publish snapshots out of order.
func (s *store) mutate(fn func() error) error {
	s.yield()
	s.mu.Lock()
	if err := fn(); err != nil {
		s.mu.Unlock()
		return err
	}
	snap := s.log.Snapshot()
	if !s.racy {
		s.cache.Store(&snap)
		s.mu.Unlock()
		s.yield()
		return nil
	}
	s.mu.Unlock()
	s.yield()
	s.cache.Store(&snap)
	return nil
}

// put sets key to value and republishes the read cache.
func (s *store) put(key, value string) error {
	return s.mutate(func() error { return s.log.Put(key, value) })
}

// delete removes key and republishes the read cache.
func (s *store) delete(key string) error {
	return s.mutate(func() error { return s.log.Delete(key) })
}

// get returns the value of key and whether it is present. It reads the
// published snapshot and never takes the lock, which is the whole
// reason the cache is there.
func (s *store) get(key string) (string, bool) {
	s.yield()
	v, ok := (*s.cache.Load())[key]
	return v, ok
}
