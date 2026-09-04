package walstore_test

import (
	"errors"
	"testing"

	"github.com/tmc/ftusageexample/walstore"
)

// A shortVolume is a volume whose next segment write can be armed to
// write only part of the record and report an error, the way a file
// write does when the disk fills or the device fails.
//
// It is here rather than in fuzztape/faults because a
// faults.ReadWriter write is all or nothing: it either passes the
// whole buffer through or returns (0, err). A short write — the one
// that leaves a partial record behind on the log — is the case that
// package cannot express.
type shortVolume struct {
	*walstore.MemVolume

	armed bool  // arm the next write to fall short
	short int   // bytes of the record to write
	err   error // error to report along with them
}

// arm arms the next write to write n bytes of the record and report
// err.
func (v *shortVolume) arm(n int, err error) {
	v.armed, v.short, v.err = true, n, err
}

func (v *shortVolume) Append(name string) (walstore.Segment, error) {
	seg, err := v.MemVolume.Append(name)
	if err != nil {
		return nil, err
	}
	return &shortSegment{Segment: seg, vol: v}, nil
}

type shortSegment struct {
	walstore.Segment
	vol *shortVolume
}

func (s *shortSegment) Write(p []byte) (int, error) {
	if !s.vol.armed {
		return s.Segment.Write(p)
	}
	s.vol.armed = false
	n := min(s.vol.short, len(p))
	if _, err := s.Segment.Write(p[:n]); err != nil {
		return 0, err
	}
	return n, s.vol.err
}

var errDisk = errors.New("simulated disk failure")

// TestShortWriteKeepsSyncedRecords pins the durability contract at
// the one place a partial write puts it in question: a record that
// went in half way, an error the caller saw and retried, and a Sync
// that acknowledged everything after it. Sync said those records are
// durable, so a reopen must hold them, whatever the log had to be
// repaired to get there.
func TestShortWriteKeepsSyncedRecords(t *testing.T) {
	vol := &shortVolume{MemVolume: new(walstore.MemVolume)}
	opts := &walstore.Options{SegmentSize: 1 << 20}
	s, err := walstore.Open(vol, opts)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Put("a", "1"); err != nil {
		t.Fatal(err)
	}

	vol.arm(3, errDisk)
	if err := s.Put("b", "2"); err == nil {
		t.Fatal(`Put("b") after a short write = nil, want an error`)
	}

	// The caller saw the error, retried, and synced: from here on
	// every one of these records is acknowledged as durable.
	for _, kv := range [][2]string{{"b", "2"}, {"c", "3"}} {
		if err := s.Put(kv[0], kv[1]); err != nil {
			t.Fatalf("Put(%q) after the retry: %v", kv[0], err)
		}
	}
	if err := s.Sync(); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	s, err = walstore.Open(vol, opts)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer s.Close()
	want := map[string]string{"a": "1", "b": "2", "c": "3"}
	for k, v := range want {
		if got, ok := s.Get(k); !ok || got != v {
			t.Errorf("Get(%q) = %q, %v after reopen, want %q; contents %v", k, got, ok, v, s.Snapshot())
		}
	}
}

// TestShortWriteThenRoll is the same damage, left behind in a segment
// the log then rolls past. A torn record is tolerated only at the end
// of the last segment, so one left in the middle of any other is a
// hole, and the whole store fails to open.
func TestShortWriteThenRoll(t *testing.T) {
	vol := &shortVolume{MemVolume: new(walstore.MemVolume)}
	opts := &walstore.Options{SegmentSize: 16}
	s, err := walstore.Open(vol, opts)
	if err != nil {
		t.Fatal(err)
	}
	vol.arm(2, errDisk)
	if err := s.Put("a", "1"); err == nil {
		t.Fatal(`Put("a") after a short write = nil, want an error`)
	}
	for len(s.Segments()) < 2 {
		if err := s.Put("k", "vvvv"); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if s, err = walstore.Open(vol, opts); err != nil {
		t.Fatalf("reopen after a short write and a rollover: %v", err)
	}
	defer s.Close()
	if got, ok := s.Get("k"); !ok || got != "vvvv" {
		t.Errorf(`Get("k") = %q, %v after reopen, want "vvvv"`, got, ok)
	}
}
