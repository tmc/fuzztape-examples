package walstore_test

import (
	"errors"
	"io"
	"testing"

	"github.com/tmc/ftusageexample/walstore"
	"github.com/tmc/fuzztape"
	"github.com/tmc/fuzztape/faults"
	"github.com/tmc/fuzztape/model"
)

// A faultVolume is a volume whose segment writes and replay reads all
// pass through one faults.ReadWriter, so that a fault armed by the
// tape lands on the store's own I/O rather than on a probe write the
// test makes for it.
//
// The endpoint is the volume rather than each segment because a fault
// is armed before it is known which segment the next write goes to: a
// rollover between the arming op and the write would otherwise leave
// the fault armed on a segment nothing writes to again.
type faultVolume struct {
	*walstore.MemVolume

	rw  faults.ReadWriter // armed by the fault ops
	seg walstore.Segment  // segment rw.Write writes to
	rd  io.Reader         // reader rw.Read reads from

	// short arms the next write to write only shortN bytes of the
	// record and report shortErr, which faults.ReadWriter cannot
	// express: its writes are all or nothing.
	short    bool
	shortN   int
	shortErr error
}

func newFaultVolume() *faultVolume {
	fv := &faultVolume{MemVolume: new(walstore.MemVolume)}
	fv.rw.RW = (*faultEndpoint)(fv)
	return fv
}

// A faultEndpoint is the volume's live I/O, seen as one endpoint for
// faults.ReadWriter to wrap.
type faultEndpoint faultVolume

func (e *faultEndpoint) Write(p []byte) (int, error) { return e.seg.Write(p) }
func (e *faultEndpoint) Read(p []byte) (int, error)  { return e.rd.Read(p) }

func (v *faultVolume) Append(name string) (walstore.Segment, error) {
	seg, err := v.MemVolume.Append(name)
	if err != nil {
		return nil, err
	}
	v.seg = seg
	return &faultSegment{Segment: seg, vol: v}, nil
}

func (v *faultVolume) Open(name string) (io.ReadCloser, int64, error) {
	rc, size, err := v.MemVolume.Open(name)
	if err != nil {
		return nil, 0, err
	}
	v.rd = rc
	return faultReader{rc: rc, vol: v}, size, nil
}

// A faultSegment is an append handle whose writes go through the
// volume's armed endpoint.
type faultSegment struct {
	walstore.Segment
	vol *faultVolume
}

func (s *faultSegment) Write(p []byte) (int, error) {
	s.vol.seg = s.Segment
	if s.vol.short {
		s.vol.short = false
		n := min(s.vol.shortN, len(p))
		if _, err := s.Segment.Write(p[:n]); err != nil {
			return 0, err
		}
		return n, s.vol.shortErr
	}
	return s.vol.rw.Write(p)
}

// A faultReader reads a segment back through the volume's armed
// endpoint, so that a read fault lands on replay.
type faultReader struct {
	rc  io.ReadCloser
	vol *faultVolume
}

func (r faultReader) Read(p []byte) (int, error) {
	r.vol.rd = r.rc
	return r.vol.rw.Read(p)
}

func (r faultReader) Close() error { return r.rc.Close() }

// shortWriteOp arms the next segment write to write 1 to max-1 bytes
// of the record and report an error: the fault that leaves a partial
// record in the middle of the log.
//
// It is a local op because fuzztape/faults has no short-write fault
// today. Once it grows one this belongs there.
func shortWriteOp(name string, max int) fuzztape.Op[faultPair] {
	errs := []error{io.ErrShortWrite, errors.New("simulated partial disk write")}
	return fuzztape.Op[faultPair]{
		Name: name,
		Apply: func(t *fuzztape.T, p faultPair) {
			v := p.SUT.vol
			v.short, v.shortN, v.shortErr = true, 1+t.IntN(max-1), fuzztape.Pick(t.Tape, errs)
		},
	}
}

type faultStoreUnderTest struct {
	vol   *faultVolume
	store *walstore.Store
	opts  walstore.Options
}

// reopen replaces the store with one opened afresh on the same
// volume. A read fault is one-shot, so an Open it breaks is retried
// once: the point of the op is what the log holds, not that a
// half-read replay fails.
func (s *faultStoreUnderTest) reopen(t *fuzztape.T) {
	store, err := walstore.Open(s.vol, &s.opts)
	if err != nil {
		if store, err = walstore.Open(s.vol, &s.opts); err != nil {
			t.Fatalf("reopen: %v", err)
		}
	}
	s.store = store
}

type faultPair = model.Pair[*faultStoreUnderTest, *logModel]

func faultMachine() fuzztape.Machine[faultPair] {
	return fuzztape.Machine[faultPair]{
		Name:   "FuzzFaultStore",
		Bubble: true,
		Init: model.Init(
			func(t *fuzztape.T) *faultStoreUnderTest {
				s := &faultStoreUnderTest{
					vol:  newFaultVolume(),
					opts: walstore.Options{SegmentSize: int64(fuzztape.IntRange(16, 64)(t.Tape))},
				}
				store, err := walstore.Open(s.vol, &s.opts)
				if err != nil {
					t.Fatalf("open: %v", err)
				}
				s.store = store
				t.Cleanup(func() { s.store.Close() })
				return s
			},
			func(t *fuzztape.T) *logModel { return newLogModel() },
		),
		Ops: []fuzztape.Op[faultPair]{
			{
				// A put that reports an error wrote nothing the
				// store kept, so the model does not move.
				Name: "put",
				Apply: func(t *fuzztape.T, p faultPair) {
					kv := genKeyValue(t.Tape)
					if err := p.SUT.store.Put(kv.Key, kv.Value); err == nil {
						p.Model.put(kv)
					}
				},
			},
			faults.FailWriteOp("fail_write", func(p faultPair) *faults.ReadWriter {
				return &p.SUT.vol.rw
			}, io.ErrShortWrite, errors.New("simulated disk I/O error")),
			faults.FailReadOp("fail_read", func(p faultPair) *faults.ReadWriter {
				return &p.SUT.vol.rw
			}, io.ErrUnexpectedEOF, errors.New("simulated network read error")),
			shortWriteOp("short_write", 8),
			{
				Name: "sync",
				Apply: func(t *fuzztape.T, p faultPair) {
					if err := p.SUT.store.Sync(); err == nil {
						p.Model.sync()
					}
				},
			},
			{
				Name: "reopen",
				Apply: func(t *fuzztape.T, p faultPair) {
					if err := p.SUT.store.Close(); err != nil {
						t.Fatalf("close: %v", err)
					}
					p.SUT.reopen(t)
					p.Model.recover(t, p.SUT.store.Snapshot())
				},
			},
			{
				Name: "crash",
				Apply: func(t *fuzztape.T, p faultPair) {
					segs := p.SUT.store.Segments()
					name := segs[len(segs)-1]
					lo, hi := p.SUT.vol.SyncedSize(name), p.SUT.vol.Size(name)
					cut := lo + int64(t.IntN(int(hi-lo)+1))
					if err := p.SUT.vol.Crash(name, cut); err != nil {
						t.Fatalf("crash: %v", err)
					}
					p.SUT.reopen(t)
					p.Model.recover(t, p.SUT.store.Snapshot())
				},
			},
		},
		Check: func(t *fuzztape.T, p faultPair) {
			for k, want := range p.Model.live {
				got, ok := p.SUT.store.Get(k)
				if !ok || got != want {
					t.Fatalf("key %q: got %q, want %q", k, got, want)
				}
			}
		},
		MaxOps: 24,
	}
}

func TestFaultMachine(t *testing.T) {
	m := faultMachine()
	m.Run(t, 200)
}
