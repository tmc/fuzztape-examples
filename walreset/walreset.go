package walreset

import "github.com/tmc/fuzztape/sched"

// store is the part of a WAL implementation relevant to the WAL-reset
// bug. Backfill is the WAL-index's claim about the number of frames
// copied to the database. Copied is the number actually copied from the
// current WAL generation.
type store struct {
	sched *sched.Scheduler

	generation int
	frames     int
	backfill   int
	copied     int
	buggy      bool
}

// newStore returns a store whose first checkpoint has completed. The WAL has
// one frame, and the next writer may reset it. With buggy true,
// Checkpoint models SQLite before the WAL-reset fix.
func newStore(s *sched.Scheduler, buggy bool) *store {
	return &store{
		sched:      s,
		generation: 1,
		frames:     1,
		backfill:   1,
		copied:     1,
		buggy:      buggy,
	}
}

// checkpoint starts a checkpoint. It takes its view of the WAL, then
// yields at the point where a concurrent writer can reset the WAL.
func (s *store) checkpoint() {
	generation, frames := s.generation, s.frames
	s.sched.Yield()
	if !s.buggy && generation != s.generation {
		return
	}

	// Before the fix, this update used the old WAL's frame count even
	// if a writer had reset the WAL while the checkpoint was starting.
	// The fixed path rejects that stale view above.
	s.backfill = frames
	if generation == s.generation {
		s.copied = min(frames, s.frames)
	}
}

// write commits one frame. A complete checkpoint permits a writer to
// reuse the WAL from frame zero, which starts a new generation.
func (s *store) write() {
	if s.backfill == s.frames {
		s.generation++
		s.frames, s.backfill, s.copied = 0, 0, 0
	}
	s.frames++
}

// claimedBackfill returns the WAL-index backfill mark.
func (s *store) claimedBackfill() int { return s.backfill }

// copiedBackfill returns the frames physically copied from this WAL
// generation.
func (s *store) copiedBackfill() int { return s.copied }
