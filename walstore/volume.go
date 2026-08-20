package walstore

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"sync"
)

// A Volume holds the segments of a log. It is the storage a [Store]
// keeps its records on: a flat namespace of append-only segments,
// which is all a write-ahead log needs from a filesystem.
//
// The interface is here so that a test can supply a volume whose
// writes fail, whose writes vanish, and whose segments can be cut
// short the way a crash cuts them short.
type Volume interface {
	// Append returns a handle appending to the named segment,
	// creating it if it does not exist.
	Append(name string) (Segment, error)

	// Open returns a reader over the named segment and its size.
	Open(name string) (io.ReadCloser, int64, error)

	// Truncate shortens the named segment to n bytes. It is how a
	// store repairs a log a crash cut short.
	Truncate(name string, n int64) error

	// List returns the names of every segment, in the order they
	// were created.
	List() ([]string, error)

	// Remove deletes the named segment.
	Remove(name string) error
}

// A Segment is an open append handle to one segment of a log.
type Segment interface {
	io.WriteCloser

	// Sync makes every preceding Write durable.
	Sync() error
}

// ErrNotExist reports a segment that is not on the volume.
var ErrNotExist = errors.New("walstore: segment does not exist")

// A MemVolume is a [Volume] held in memory. The zero value is ready
// to use, and safe for concurrent use.
//
// It tracks each segment's durable prefix, so a test can cut a
// segment back to any point a real crash could have cut it: no
// further back than [MemVolume.SyncedSize], and no further forward
// than the bytes actually written.
type MemVolume struct {
	mu     sync.Mutex
	names  []string
	data   map[string][]byte
	synced map[string]int64
}

// segment returns the stored bytes of name, creating the segment if
// create is set. The caller must hold v.mu.
func (v *MemVolume) segment(name string, create bool) ([]byte, bool) {
	if v.data == nil {
		if !create {
			return nil, false
		}
		v.data, v.synced = make(map[string][]byte), make(map[string]int64)
	}
	b, ok := v.data[name]
	if !ok && create {
		v.data[name], v.synced[name] = nil, 0
		v.names = append(v.names, name)
		return nil, true
	}
	return b, ok
}

// Append implements [Volume].
func (v *MemVolume) Append(name string) (Segment, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.segment(name, true)
	return &memSegment{vol: v, name: name}, nil
}

// Open implements [Volume].
func (v *MemVolume) Open(name string) (io.ReadCloser, int64, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	b, ok := v.segment(name, false)
	if !ok {
		return nil, 0, fmt.Errorf("open %s: %w", name, ErrNotExist)
	}
	return io.NopCloser(newReaderAt(b)), int64(len(b)), nil
}

// List implements [Volume].
func (v *MemVolume) List() ([]string, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	return slices.Clone(v.names), nil
}

// Remove implements [Volume].
func (v *MemVolume) Remove(name string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if _, ok := v.segment(name, false); !ok {
		return fmt.Errorf("remove %s: %w", name, ErrNotExist)
	}
	delete(v.data, name)
	delete(v.synced, name)
	v.names = slices.DeleteFunc(v.names, func(s string) bool { return s == name })
	return nil
}

// Truncate implements [Volume].
func (v *MemVolume) Truncate(name string, n int64) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	b, ok := v.segment(name, false)
	if !ok {
		return fmt.Errorf("truncate %s: %w", name, ErrNotExist)
	}
	if n < 0 || n > int64(len(b)) {
		return fmt.Errorf("truncate %s: %d bytes is outside [0, %d]", name, n, len(b))
	}
	v.data[name] = b[:n:n]
	v.synced[name] = min(v.synced[name], n)
	return nil
}

// Size returns the number of bytes written to the named segment.
func (v *MemVolume) Size(name string) int64 {
	v.mu.Lock()
	defer v.mu.Unlock()
	b, _ := v.segment(name, false)
	return int64(len(b))
}

// SyncedSize returns the number of bytes of the named segment that
// [Segment.Sync] has made durable. It is the earliest point a crash
// may cut the segment back to: everything before it was acknowledged.
func (v *MemVolume) SyncedSize(name string) int64 {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.synced == nil {
		return 0
	}
	return v.synced[name]
}

// Crash cuts the named segment back to n bytes, discarding the rest,
// as a crash discards whatever a write-ahead log had not yet made
// durable. It reports an error if n is outside the range a crash
// could have produced: before the segment's durable prefix, or past
// its end.
func (v *MemVolume) Crash(name string, n int64) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	b, ok := v.segment(name, false)
	if !ok {
		return fmt.Errorf("crash %s: %w", name, ErrNotExist)
	}
	if n < v.synced[name] || n > int64(len(b)) {
		return fmt.Errorf("crash %s: %d bytes is outside the durable range [%d, %d]",
			name, n, v.synced[name], len(b))
	}
	// Whatever survived the crash is on the volume, so it is durable
	// from here on: a second crash may not cut it away again.
	v.data[name], v.synced[name] = b[:n:n], n
	return nil
}

// memSegment is an append handle returned by [MemVolume.Append].
type memSegment struct {
	vol    *MemVolume
	name   string
	closed bool
}

func (s *memSegment) Write(p []byte) (int, error) {
	if s.closed {
		return 0, fmt.Errorf("write %s: segment is closed", s.name)
	}
	s.vol.mu.Lock()
	defer s.vol.mu.Unlock()
	s.vol.data[s.name] = append(s.vol.data[s.name], p...)
	return len(p), nil
}

func (s *memSegment) Sync() error {
	if s.closed {
		return fmt.Errorf("sync %s: segment is closed", s.name)
	}
	s.vol.mu.Lock()
	defer s.vol.mu.Unlock()
	s.vol.synced[s.name] = int64(len(s.vol.data[s.name]))
	return nil
}

func (s *memSegment) Close() error {
	s.closed = true
	return nil
}

// newReaderAt returns a reader over a snapshot of b, so that a
// segment appended to while it is being replayed does not change
// under the reader.
func newReaderAt(b []byte) io.Reader {
	return &sliceReader{b: slices.Clone(b)}
}

type sliceReader struct {
	b []byte
	i int
}

func (r *sliceReader) Read(p []byte) (int, error) {
	if r.i >= len(r.b) {
		return 0, io.EOF
	}
	n := copy(p, r.b[r.i:])
	r.i += n
	return n, nil
}
