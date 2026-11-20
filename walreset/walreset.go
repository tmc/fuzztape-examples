package walreset

import (
	"slices"

	"github.com/tmc/fuzztape/sched"
)

// numPages is the number of database pages modeled by the store.
const numPages = 4

// A frame is one committed WAL entry overwriting a single database page.
type frame struct {
	page int
	val  int
}

// store models the WAL frame log, database page array, and WAL-index
// backfill mark involved in SQLite's WAL-reset bug.
//
// Each write appends a frame with a monotonically increasing value to
// wal; when backfill equals len(wal), a writer may reset the WAL and
// begin a new generation. A checkpoint copies unbackfilled frames from
// wal into db and advances backfill.
type store struct {
	sched *sched.Scheduler

	generation int
	wal        []frame
	db         [numPages]int
	backfill   int
	nextVal    int
	buggy      bool
}

// newStore returns a store whose first checkpoint has completed. The
// WAL holds one frame in generation 1, already copied to db[0], so the
// next writer may reset it. With buggy true, checkpoint models SQLite
// before the WAL-reset fix.
func newStore(s *sched.Scheduler, buggy bool) *store {
	st := &store{
		sched:      s,
		generation: 1,
		wal:        []frame{{page: 0, val: 1}},
		backfill:   1,
		nextVal:    1,
		buggy:      buggy,
	}
	st.db[0] = 1
	return st
}

func (s *store) yield() {
	if s.sched != nil {
		s.sched.Yield()
	}
}

// checkpoint copies committed WAL frames to db and advances backfill.
// It snapshots the current WAL generation and frames, then yields at
// the point where a concurrent writer can reset the WAL or another
// checkpoint can advance backfill.
func (s *store) checkpoint() {
	gen := s.generation
	frames := slices.Clone(s.wal)
	s.yield()
	if !s.buggy && gen != s.generation {
		return
	}
	if gen == s.generation {
		if len(frames) <= s.backfill {
			return
		}
		for _, f := range frames[s.backfill:] {
			s.db[f.page] = f.val
		}
	}

	// Before the fix, a checkpoint that woke after a WAL reset wrote
	// the previous generation's frame count into the new WAL-index's
	// backfill mark without having copied the new generation's frames
	// to db. The fixed path rejects that stale view above.
	s.backfill = len(frames)
}

// write commits one frame for page. A complete checkpoint permits a
// writer to reuse the WAL from frame zero, starting a new generation.
// It yields between checking backfill == len(wal) and performing the
// reset/append so concurrent checkpoints and writers can interleave.
func (s *store) write(page int) {
	canReset := s.backfill == len(s.wal)
	s.yield()
	if canReset && s.backfill == len(s.wal) {
		s.generation++
		s.wal = nil
		s.backfill = 0
	}
	s.nextVal++
	s.wal = append(s.wal, frame{page: page, val: s.nextVal})
}
