package walstore

import (
	"encoding/binary"
	"errors"
	"io"
	"maps"
	"math"
	"testing"
)

func TestRecordRoundTrip(t *testing.T) {
	tests := []struct {
		name string
		rec  record
	}{
		{"set", record{kind: kindSet, key: "k", value: "v"}},
		{"empty value", record{kind: kindSet, key: "k"}},
		{"empty key", record{kind: kindSet, value: "v"}},
		{"delete", record{kind: kindDelete, key: "k"}},
		{"long", record{kind: kindSet, key: string(make([]byte, 300)), value: string(make([]byte, 500))}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := appendRecord(nil, tt.rec)
			r := newLogReader(newReaderAt(b), int64(len(b)))
			got, err := r.next()
			if err != nil {
				t.Fatalf("next: %v", err)
			}
			if got != tt.rec {
				t.Errorf("next = %+v, want %+v", got, tt.rec)
			}
			if r.offset() != int64(len(b)) {
				t.Errorf("offset = %d, want %d", r.offset(), len(b))
			}
		})
	}
}

// TestReopenAfterTornTail spells out by hand what the fuzztape
// machine found: a crash part way through a record leaves the log
// ending in one, and unless Open cuts the remains away, everything
// appended after them is unreachable on the next Open.
func TestReopenAfterTornTail(t *testing.T) {
	vol := new(MemVolume)
	opts := &Options{SegmentSize: 1 << 20}

	s, err := Open(vol, opts)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Put("a", "1"); err != nil {
		t.Fatal(err)
	}
	name := s.Segments()[0]
	if err := vol.Crash(name, vol.Size(name)-3); err != nil {
		t.Fatal(err)
	}

	// a was never durable, so losing it is legal; what follows is not.
	if s, err = Open(vol, opts); err != nil {
		t.Fatalf("open after crash: %v", err)
	}
	if err := s.Put("b", "2"); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	s, err = Open(vol, opts)
	if err != nil {
		t.Fatalf("open after clean close: %v", err)
	}
	defer s.Close()
	if v, ok := s.Get("b"); !ok || v != "2" {
		t.Errorf(`Get("b") = %q, %v after a clean close; contents %v`, v, ok, s.Snapshot())
	}
}

func TestReopen(t *testing.T) {
	vol := new(MemVolume)
	s, err := Open(vol, &Options{SegmentSize: 16})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"a": "1", "b": "2", "c": "3"}
	for k, v := range want {
		if err := s.Put(k, v); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Delete("b"); err != nil {
		t.Fatal(err)
	}
	delete(want, "b")
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	s, err = Open(vol, &Options{SegmentSize: 16})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if got := s.Snapshot(); !maps.Equal(got, want) {
		t.Errorf("after reopen = %v, want %v", got, want)
	}
	if len(s.Segments()) < 2 {
		t.Errorf("segments = %v, want the log to have rolled over", s.Segments())
	}
}

// errAfterReader yields at most limit bytes from r before returning err.
type errAfterReader struct {
	r     io.ReadCloser
	limit int
	err   error
	fired bool
}

func (e *errAfterReader) Read(p []byte) (int, error) {
	if e.limit <= 0 {
		e.fired = true
		return 0, e.err
	}
	if len(p) > e.limit {
		p = p[:e.limit]
	}
	n, err := e.r.Read(p)
	e.limit -= n
	return n, err
}

func (e *errAfterReader) Close() error { return e.r.Close() }

type errAfterVolume struct {
	*MemVolume
	after int
	err   error
	fired bool
}

func (v *errAfterVolume) Open(name string) (io.ReadCloser, int64, error) {
	rc, size, err := v.MemVolume.Open(name)
	if err != nil {
		return nil, 0, err
	}
	er := &errAfterReader{r: rc, limit: v.after, err: v.err}
	return &trackingReader{er: er, fired: &v.fired}, size, nil
}

type trackingReader struct {
	er    *errAfterReader
	fired *bool
}

func (t *trackingReader) Read(p []byte) (int, error) {
	n, err := t.er.Read(p)
	if t.er.fired {
		*t.fired = true
	}
	return n, err
}

func (t *trackingReader) Close() error { return t.er.Close() }

// TestOpenTransientReadErrorDoesNotTruncate verifies that a transient
// I/O read error at any byte offset inside a record fails Open without
// truncating durable synced records on disk.
func TestOpenTransientReadErrorDoesNotTruncate(t *testing.T) {
	transient := errors.New("simulated transient read error")
	for _, after := range []int{0, 1, 2, 3, 5, 10} {
		t.Run("after_"+string(rune('0'+after/10))+string(rune('0'+after%10)), func(t *testing.T) {
			vol := new(MemVolume)
			opts := &Options{SegmentSize: 1 << 20}
			s, err := Open(vol, opts)
			if err != nil {
				t.Fatal(err)
			}
			want := map[string]string{"a": "111", "b": "222"}
			for _, kv := range [][2]string{{"a", "111"}, {"b", "222"}} {
				if err := s.Put(kv[0], kv[1]); err != nil {
					t.Fatal(err)
				}
			}
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
			seg := s.Segments()[0]
			sizeBefore := vol.Size(seg)

			fv := &errAfterVolume{MemVolume: vol, after: after, err: transient}
			if _, err := Open(fv, opts); !errors.Is(err, transient) {
				t.Fatalf("Open with read error after %d bytes: err = %v, want %v", after, err, transient)
			}
			if !fv.fired {
				t.Fatalf("read fault after %d bytes did not fire", after)
			}
			if got := vol.Size(seg); got != sizeBefore {
				t.Fatalf("segment truncated from %d to %d bytes on transient read error", sizeBefore, got)
			}

			reopened, err := Open(vol, opts)
			if err != nil {
				t.Fatalf("clean reopen after transient read error: %v", err)
			}
			defer reopened.Close()
			if got := reopened.Snapshot(); !maps.Equal(got, want) {
				t.Fatalf("after clean reopen = %v, want %v", got, want)
			}
		})
	}
}

// TestRecordOverflowAndHugeLength verifies that crafted uvarint lengths
// that would wrap uint64 or exceed the remaining segment size / cap are
// rejected before allocating.
func TestRecordOverflowAndHugeLength(t *testing.T) {
	encodeHeader := func(keyLen, valLen uint64) []byte {
		b := []byte{kindSet}
		b = binary.AppendUvarint(b, keyLen)
		b = binary.AppendUvarint(b, valLen)
		return append(b, make([]byte, 8)...)
	}

	tests := []struct {
		name         string
		keyLen       uint64
		valLen       uint64
		declaredSize int64 // 0 means len(buf)
		wantErr      error
	}{
		{"wrap_key_plus_crc", math.MaxUint64 - crcLen + 1, 0, 0, errTorn},
		{"wrap_val_plus_crc", 1, math.MaxUint64 - crcLen, 0, errTorn},
		{"wrap_both_max", math.MaxUint64, math.MaxUint64, 0, errTorn},
		{"exceeds_segment", 1 << 30, 0, 0, errTorn},
		{"exceeds_cap_in_large_segment", 1 << 30, 0, 1 << 32, errCorrupt},
		{"sum_exceeds_cap", maxRecordSize, 1, 1 << 32, errCorrupt},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			buf := encodeHeader(tt.keyLen, tt.valLen)
			size := tt.declaredSize
			if size == 0 {
				size = int64(len(buf))
			}
			r := newLogReader(newReaderAt(buf), size)
			_, err := r.next()
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("next() err = %v, want %v", err, tt.wantErr)
			}
		})
	}
}
