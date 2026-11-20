package walstore

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"
)

// DefaultSegmentSize is the number of bytes a segment holds before
// the log rolls over to a new one.
const DefaultSegmentSize = 4 << 20

// Options configure a [Store]. The zero Options is usable.
type Options struct {
	// SegmentSize is the number of bytes a segment holds before the
	// log rolls over. Zero means [DefaultSegmentSize]. A small value
	// is what a test uses to reach the segment boundaries a large one
	// would take a million operations to find.
	SegmentSize int64
}

// ErrClosed reports an operation on a closed [Store].
var ErrClosed = errors.New("walstore: store is closed")

// Test hooks for negative-control canaries; always false in production.
var (
	skipTailTruncate bool
	skipRollSync     bool
	skipShortRepair  bool
)

// A Store is a key-value store backed by a write-ahead log. It is not
// safe for concurrent use.
type Store struct {
	vol  Volume
	opts Options

	live map[string]string // live keys, rebuilt by replaying the log
	segs []string          // segment names, oldest first
	next int               // number of the next segment to create
	seg  Segment           // append handle for the last segment
	size int64             // bytes in the last segment
}

// Open opens the store on vol, replaying every segment to rebuild the
// live keys. A nil opts means the zero [Options].
//
// Replay stops at the first unreadable record at the end of the last
// segment — one the segment ends part way through, or one whose
// checksum does not match — and truncates the segment there. A crash
// cuts the log short, so a record that did not make it in full was
// never acknowledged, and cutting the remains away is what keeps the
// next record appended after them readable.
//
// Truncating rather than reading past the damage is the whole of it.
// A log left with a torn record in the middle can still be appended
// to, and the append is then unreachable: every later Open stops at
// the same damaged record, and durably acknowledged records
// disappear. That the tail is discarded on a bad checksum as well as
// a short read is the same argument — a crash can leave a record
// whose remains happen to be the right length — and it is why real
// corruption of the last record is indistinguishable from a crash.
//
// The same unreadable record anywhere but at the end of the last
// segment is a hole in the log rather than a truncation, and Open
// reports it.
func Open(vol Volume, opts *Options) (*Store, error) {
	s := &Store{vol: vol, live: make(map[string]string)}
	if opts != nil {
		s.opts = *opts
	}
	if s.opts.SegmentSize <= 0 {
		s.opts.SegmentSize = DefaultSegmentSize
	}

	names, err := vol.List()
	if err != nil {
		return nil, fmt.Errorf("walstore: list segments: %w", err)
	}
	slices.SortFunc(names, compareSegments)
	s.segs = names
	if n := len(names); n > 0 {
		s.next = segmentNumber(names[n-1]) + 1
	}

	for i, name := range names {
		last := i == len(names)-1
		size, off, err := s.replay(name, last)
		if err != nil {
			return nil, err
		}
		if last && off < size && !skipTailTruncate {
			if err := vol.Truncate(name, off); err != nil {
				return nil, fmt.Errorf("walstore: repair %s: %w", name, err)
			}
			size = off
		}
		s.size = size
	}
	if len(s.segs) == 0 {
		if err := s.roll(); err != nil {
			return nil, err
		}
		return s, nil
	}
	name := s.segs[len(s.segs)-1]
	if s.seg, err = vol.Append(name); err != nil {
		return nil, fmt.Errorf("walstore: reopen %s: %w", name, err)
	}
	return s, nil
}

// replay applies the records of one segment to the live keys. It
// returns the number of bytes the segment holds and the offset just
// past the last record it could read; the two differ only when the
// segment ends in damage. An unreadable record ends the replay of the
// last segment and is an error in any other.
func (s *Store) replay(name string, last bool) (size, off int64, err error) {
	rc, size, err := s.vol.Open(name)
	if err != nil {
		return 0, 0, fmt.Errorf("walstore: %w", err)
	}
	defer rc.Close()

	r := newLogReader(rc, size)
	for {
		rec, err := r.next()
		if err == io.EOF {
			return size, r.offset(), nil
		}
		if err != nil {
			if last && (errors.Is(err, errTorn) || errors.Is(err, errCorrupt)) {
				return size, r.offset(), nil
			}
			return 0, 0, fmt.Errorf("walstore: replay %s at offset %d: %w", name, r.offset(), err)
		}
		s.apply(rec)
	}
}

// apply applies one record to the live keys.
func (s *Store) apply(r record) {
	switch r.kind {
	case kindSet:
		s.live[r.key] = r.value
	case kindDelete:
		delete(s.live, r.key)
	}
}

// Get returns the value of key and whether it is set.
func (s *Store) Get(key string) (string, bool) {
	v, ok := s.live[key]
	return v, ok
}

// Put sets key to value. It returns once the record has been written,
// which is not the same as durable: see [Store.Sync].
//
// A Put that reports an error logged nothing: whatever of the record
// reached the volume is cut away again, so the call may be retried
// and the log holds no trace of the attempt.
func (s *Store) Put(key, value string) error {
	return s.append(record{kind: kindSet, key: key, value: value})
}

// Delete removes key, logging a tombstone.
func (s *Store) Delete(key string) error {
	return s.append(record{kind: kindDelete, key: key})
}

// append logs one record and applies it.
func (s *Store) append(r record) error {
	if s.seg == nil {
		return ErrClosed
	}
	if s.size >= s.opts.SegmentSize {
		if err := s.roll(); err != nil {
			return err
		}
	}
	name := s.segs[len(s.segs)-1]
	buf := appendRecord(nil, r)
	n, err := s.seg.Write(buf)
	if err == nil && n < len(buf) {
		err = io.ErrShortWrite
	}
	if err != nil {
		if !skipShortRepair {
			if rerr := s.repair(name, n); rerr != nil {
				return rerr
			}
		}
		return fmt.Errorf("walstore: append to %s: %w", name, err)
	}
	s.size += int64(n)
	s.apply(r)
	return nil
}

// repair cuts away the n bytes a failed append left on the segment,
// so that the caller may retry it.
//
// A failed append is not the same as a crash. A crash ends the log,
// and the partial record it leaves behind is the last thing in it; a
// failed append leaves one in the middle, with every record the
// caller goes on to write — and to Sync — after it. Replay stops at
// the first unreadable record, so leaving the remains in place would
// hide records that were acknowledged as durable. Cutting them away
// is what keeps the log a log.
//
// If the remains cannot be cut away the store is broken rather than
// merely failed: every later append would be unreachable. It closes
// itself, and says so.
func (s *Store) repair(name string, n int) error {
	if n <= 0 {
		return nil
	}
	if err := s.vol.Truncate(name, s.size); err != nil {
		s.seg.Close()
		s.seg = nil
		return fmt.Errorf("walstore: repair %s after a short append: %w", name, err)
	}
	return nil
}

// roll seals the active segment and starts a new one.
func (s *Store) roll() error {
	if s.seg != nil && !skipRollSync {
		if err := s.seg.Sync(); err != nil {
			return fmt.Errorf("walstore: sync %s: %w", s.segs[len(s.segs)-1], err)
		}
	}
	name := segmentName(s.next)
	seg, err := s.vol.Append(name)
	if err != nil {
		return fmt.Errorf("walstore: create %s: %w", name, err)
	}
	if s.seg != nil {
		if err := s.seg.Close(); err != nil {
			seg.Close()
			return fmt.Errorf("walstore: close %s: %w", s.segs[len(s.segs)-1], err)
		}
	}
	s.seg, s.size = seg, 0
	s.segs = append(s.segs, name)
	s.next++
	return nil
}

// Sync makes every record written before it durable. A crash after it
// returns loses nothing written before it.
func (s *Store) Sync() error {
	if s.seg == nil {
		return ErrClosed
	}
	if err := s.seg.Sync(); err != nil {
		return fmt.Errorf("walstore: sync %s: %w", s.segs[len(s.segs)-1], err)
	}
	return nil
}

// Close syncs the log and releases the active segment. The store is
// unusable afterward.
func (s *Store) Close() error {
	if s.seg == nil {
		return nil
	}
	err := s.seg.Sync()
	if cerr := s.seg.Close(); err == nil {
		err = cerr
	}
	s.seg = nil
	if err != nil {
		return fmt.Errorf("walstore: close: %w", err)
	}
	return nil
}

// Snapshot returns a copy of the live keys. It is what a test
// compares against a reference model.
func (s *Store) Snapshot() map[string]string {
	return maps.Clone(s.live)
}

// Segments returns the names of the log's segments, oldest first.
func (s *Store) Segments() []string {
	return slices.Clone(s.segs)
}

// segmentName returns the name of segment n.
func segmentName(n int) string {
	return fmt.Sprintf("seg-%06d.log", n)
}

// segmentNumber returns the number in a segment name, or -1.
func segmentNumber(name string) int {
	s, ok := strings.CutPrefix(name, "seg-")
	if !ok {
		return -1
	}
	s, ok = strings.CutSuffix(s, ".log")
	if !ok {
		return -1
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return -1
	}
	return n
}

// compareSegments orders segments by age, oldest first.
func compareSegments(a, b string) int {
	return segmentNumber(a) - segmentNumber(b)
}
