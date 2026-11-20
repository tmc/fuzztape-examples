package walstore_test

import (
	"errors"
	"io"
	"maps"
	"testing"

	"github.com/tmc/ftusageexample/walstore"
	"github.com/tmc/fuzztape"
	"github.com/tmc/fuzztape/faults"
	"github.com/tmc/fuzztape/model"
)

// faultCounts records how many times armed faults actually reached the
// store and caused a store-visible error.
type faultCounts struct {
	writeErrs    int
	readErrs     int
	midReadErrs  int
	syncErrs     int
	appendErrs   int
	truncateErrs int
}

// A faultVolume wraps a MemVolume with one-shot fault injection across
// writes, short writes, reads (both start-of-segment and mid-record),
// syncs, segment creation (Append), and truncation (Truncate).
type faultVolume struct {
	*walstore.MemVolume

	rw  faults.ReadWriter // armed by faults.FailWriteOp / faults.FailReadOp
	seg walstore.Segment  // segment rw.Write writes to
	rd  io.Reader         // reader rw.Read reads from

	// short arms the next write to write only shortN bytes of the
	// record and report shortErr, which faults.ReadWriter cannot
	// express: its writes are all or nothing.
	short    bool
	shortN   int
	shortErr error

	// midRead arms a read error after delivering midReadAfter bytes in
	// a short chunk so that bufio.NewReader refills mid-record, landing
	// the error inside readUvarint or io.ReadFull.
	midReadErr   error
	midReadAfter int

	// One-shot errors for volume/segment control operations.
	syncErr     error
	appendErr   error
	truncateErr error

	// Per-operation fired flags so the harness only tolerates errors
	// that a genuinely armed fault produced.
	writeFaultFired    bool
	readFaultFired     bool
	syncFaultFired     bool
	appendFaultFired   bool
	truncateFaultFired bool

	counts *faultCounts
}

func newFaultVolume(counts *faultCounts) *faultVolume {
	fv := &faultVolume{
		MemVolume: new(walstore.MemVolume),
		counts:    counts,
	}
	fv.rw.RW = (*faultEndpoint)(fv)
	return fv
}

func (v *faultVolume) clearFired() {
	v.writeFaultFired = false
	v.readFaultFired = false
	v.syncFaultFired = false
	v.appendFaultFired = false
	v.truncateFaultFired = false
}

func (v *faultVolume) clearArmed() {
	v.short = false
	v.midReadErr = nil
	v.syncErr = nil
	v.appendErr = nil
	v.truncateErr = nil
}

func (v *faultVolume) anyWritePathFaultFired() bool {
	return v.writeFaultFired || v.syncFaultFired || v.appendFaultFired || v.truncateFaultFired
}

func (v *faultVolume) anyOpenFaultFired() bool {
	return v.readFaultFired || v.appendFaultFired || v.truncateFaultFired
}

// A faultEndpoint is the volume's live I/O, seen as one endpoint for
// faults.ReadWriter to wrap.
type faultEndpoint faultVolume

func (e *faultEndpoint) Write(p []byte) (int, error) { return e.seg.Write(p) }
func (e *faultEndpoint) Read(p []byte) (int, error)  { return e.rd.Read(p) }

func (v *faultVolume) Append(name string) (walstore.Segment, error) {
	if v.appendErr != nil {
		err := v.appendErr
		v.appendErr = nil
		v.appendFaultFired = true
		if v.counts != nil {
			v.counts.appendErrs++
		}
		return nil, err
	}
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

func (v *faultVolume) Truncate(name string, n int64) error {
	if v.truncateErr != nil {
		err := v.truncateErr
		v.truncateErr = nil
		v.truncateFaultFired = true
		if v.counts != nil {
			v.counts.truncateErrs++
		}
		return err
	}
	return v.MemVolume.Truncate(name, n)
}

// A faultSegment is an append handle whose writes and syncs go through
// the volume's armed fault state.
type faultSegment struct {
	walstore.Segment
	vol *faultVolume
}

func (s *faultSegment) Write(p []byte) (int, error) {
	s.vol.seg = s.Segment
	if s.vol.short {
		s.vol.short = false
		s.vol.writeFaultFired = true
		if s.vol.counts != nil {
			s.vol.counts.writeErrs++
		}
		n := min(s.vol.shortN, len(p))
		if _, err := s.Segment.Write(p[:n]); err != nil {
			return 0, err
		}
		return n, s.vol.shortErr
	}
	n, err := s.vol.rw.Write(p)
	if err != nil {
		s.vol.writeFaultFired = true
		if s.vol.counts != nil {
			s.vol.counts.writeErrs++
		}
	}
	return n, err
}

func (s *faultSegment) Sync() error {
	if s.vol.syncErr != nil {
		err := s.vol.syncErr
		s.vol.syncErr = nil
		s.vol.syncFaultFired = true
		if s.vol.counts != nil {
			s.vol.counts.syncErrs++
		}
		return err
	}
	return s.Segment.Sync()
}

// A faultReader reads a segment back through the volume's armed
// endpoint, supporting both start-of-read and mid-record read faults.
type faultReader struct {
	rc  io.ReadCloser
	vol *faultVolume
}

func (r faultReader) Read(p []byte) (int, error) {
	v := r.vol
	if v.midReadErr != nil {
		if v.midReadAfter > 0 {
			if len(p) > v.midReadAfter {
				p = p[:v.midReadAfter]
			}
			n, err := r.rc.Read(p)
			v.midReadAfter -= n
			return n, err
		}
		err := v.midReadErr
		v.midReadErr = nil
		v.readFaultFired = true
		if v.counts != nil {
			v.counts.readErrs++
			v.counts.midReadErrs++
		}
		return 0, err
	}
	v.rd = r.rc
	n, err := v.rw.Read(p)
	if err != nil && err != io.EOF {
		v.readFaultFired = true
		if v.counts != nil {
			v.counts.readErrs++
		}
	}
	return n, err
}

func (r faultReader) Close() error { return r.rc.Close() }

// shortWriteOp arms the next segment write to write 1 to max-1 bytes
// of the record and report an error: the fault that leaves a partial
// record in the middle of the log.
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

// midReadOp arms a transient read error after 1..max bytes have been
// returned, forcing bufio.Reader to refill mid-record so errors land
// inside readUvarint and io.ReadFull.
func midReadOp(name string, max int) fuzztape.Op[faultPair] {
	errs := []error{
		errors.New("simulated mid-record disk read error"),
		errors.New("simulated mid-record network read error"),
	}
	return fuzztape.Op[faultPair]{
		Name: name,
		Apply: func(t *fuzztape.T, p faultPair) {
			v := p.SUT.vol
			v.midReadAfter = 1 + t.IntN(max)
			v.midReadErr = fuzztape.Pick(t.Tape, errs)
		},
	}
}

func failSyncOp(name string) fuzztape.Op[faultPair] {
	errSync := errors.New("simulated sync I/O error")
	return fuzztape.Op[faultPair]{
		Name: name,
		Apply: func(t *fuzztape.T, p faultPair) {
			p.SUT.vol.syncErr = errSync
		},
	}
}

func failAppendOp(name string) fuzztape.Op[faultPair] {
	errAppend := errors.New("simulated segment create/open error")
	return fuzztape.Op[faultPair]{
		Name: name,
		Apply: func(t *fuzztape.T, p faultPair) {
			p.SUT.vol.appendErr = errAppend
		},
	}
}

func failTruncateOp(name string) fuzztape.Op[faultPair] {
	errTruncate := errors.New("simulated truncate I/O error")
	return fuzztape.Op[faultPair]{
		Name: name,
		Apply: func(t *fuzztape.T, p faultPair) {
			p.SUT.vol.truncateErr = errTruncate
		},
	}
}

type faultStoreUnderTest struct {
	vol    *faultVolume
	store  *walstore.Store
	opts   walstore.Options
	broken bool // true after a failed short-write repair self-closed the store
}

func (s *faultStoreUnderTest) snapshot() map[string]string { return s.store.Snapshot() }

// noteWriteError verifies that a Put or Delete error came from an armed
// fault (or from a store that already self-closed on a failed repair).
func (s *faultStoreUnderTest) noteWriteError(t *fuzztape.T, op string, err error) {
	if s.vol.truncateFaultFired {
		s.broken = true
		return
	}
	if s.vol.anyWritePathFaultFired() {
		return
	}
	if s.broken && errors.Is(err, walstore.ErrClosed) {
		return
	}
	t.Fatalf("%s failed without armed fault: %v", op, err)
}

// reopen replaces the store with one opened afresh on the same volume.
// An Open failure is retried only when an armed one-shot fault actually
// fired; any unexpected Open error fails the test immediately.
func (s *faultStoreUnderTest) reopen(t *fuzztape.T) {
	for {
		s.vol.clearFired()
		store, err := walstore.Open(s.vol, &s.opts)
		if err == nil {
			s.store = store
			s.broken = false
			return
		}
		if !s.vol.anyOpenFaultFired() {
			t.Fatalf("reopen failed without armed fault: %v", err)
		}
	}
}

type faultPair = model.Pair[*faultStoreUnderTest, *logModel]

func faultMachine() fuzztape.Machine[faultPair] {
	return faultMachineWithCounts(nil)
}

func faultMachineWithCounts(counts *faultCounts) fuzztape.Machine[faultPair] {
	return fuzztape.Machine[faultPair]{
		Name:   "FuzzFaultStore",
		Bubble: true,
		Init: model.Init(
			func(t *fuzztape.T) *faultStoreUnderTest {
				s := &faultStoreUnderTest{
					vol:  newFaultVolume(counts),
					opts: walstore.Options{SegmentSize: int64(fuzztape.IntRange(16, 64)(t.Tape))},
				}
				store, err := walstore.Open(s.vol, &s.opts)
				if err != nil {
					t.Fatalf("open: %v", err)
				}
				s.store = store
				t.Cleanup(func() {
					s.vol.clearArmed()
					s.store.Close()
				})
				return s
			},
			func(t *fuzztape.T) *logModel { return newLogModel() },
		),
		Ops: []fuzztape.Op[faultPair]{
			{
				// A put that reports an error wrote nothing the
				// store kept, so the model does not move.
				Name:   "put",
				Weight: 4,
				Apply: func(t *fuzztape.T, p faultPair) {
					kv := genKeyValue(t.Tape)
					p.SUT.vol.clearFired()
					if err := p.SUT.store.Put(kv.Key, kv.Value); err == nil {
						p.Model.put(kv)
					} else {
						p.SUT.noteWriteError(t, "put", err)
					}
				},
			},
			{
				Name:   "delete",
				Weight: 2,
				Apply: func(t *fuzztape.T, p faultPair) {
					key := genKey(t.Tape)
					p.SUT.vol.clearFired()
					if err := p.SUT.store.Delete(key); err == nil {
						p.Model.delete(key)
					} else {
						p.SUT.noteWriteError(t, "delete", err)
					}
				},
			},
			{
				Name:   "get",
				Weight: 2,
				Apply: func(t *fuzztape.T, p faultPair) {
					key := genKey(t.Tape)
					v, ok := p.SUT.store.Get(key)
					got := result{Value: v, OK: ok}
					want := p.Model.get(key)
					if got != want {
						t.Fatalf("get(%q) = %+v, want %+v", key, got, want)
					}
				},
			},
			faults.FailWriteOp("fail_write", func(p faultPair) *faults.ReadWriter {
				return &p.SUT.vol.rw
			}, io.ErrShortWrite, errors.New("simulated disk I/O error")),
			faults.FailReadOp("fail_read", func(p faultPair) *faults.ReadWriter {
				return &p.SUT.vol.rw
			}, errors.New("simulated disk read error"), errors.New("simulated network read error")),
			midReadOp("mid_read", 12),
			shortWriteOp("short_write", 8),
			failSyncOp("fail_sync"),
			failAppendOp("fail_append"),
			failTruncateOp("fail_truncate"),
			{
				Name:   "sync",
				Weight: 2,
				Apply: func(t *fuzztape.T, p faultPair) {
					p.SUT.vol.clearFired()
					if err := p.SUT.store.Sync(); err == nil {
						p.Model.sync()
					} else if !p.SUT.vol.syncFaultFired && !(p.SUT.broken && errors.Is(err, walstore.ErrClosed)) {
						t.Fatalf("sync failed without armed fault: %v", err)
					}
				},
			},
			{
				// A clean close syncs the log and must lose nothing.
				// Only if Close itself failed due to an armed sync
				// fault, or the store had already self-closed on a
				// repair failure, is durability left unsynced.
				Name:   "reopen",
				Weight: 2,
				Apply: func(t *fuzztape.T, p faultPair) {
					p.SUT.vol.clearFired()
					wasBroken := p.SUT.broken
					err := p.SUT.store.Close()
					if err != nil && !p.SUT.vol.syncFaultFired {
						t.Fatalf("close failed without armed sync fault: %v", err)
					}
					p.SUT.reopen(t)
					if err == nil && !wasBroken {
						p.Model.sync()
					}
				},
			},
			{
				Name:   "crash",
				Weight: 2,
				Apply: func(t *fuzztape.T, p faultPair) {
					crashVolume(t, p.SUT.vol.MemVolume)
					p.SUT.reopen(t)
					p.Model.recover(t, p.SUT.store.Snapshot())
				},
			},
		},
		Check: model.EqualFunc(
			(*faultStoreUnderTest).snapshot,
			func(m *logModel) map[string]string { return m.live },
			maps.Equal,
		),
		MaxOps: 32,
	}
}

func FuzzFaultStore(f *testing.F) { faultMachine().Fuzz(f) }

func TestFaultMachine(t *testing.T) {
	m := faultMachine()
	m.Run(t, 200)
}
