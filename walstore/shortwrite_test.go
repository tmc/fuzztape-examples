package walstore_test

import (
	"errors"
	"io"
	"testing"

	"github.com/tmc/fuzztape-examples/walstore"
	"github.com/tmc/fuzztape/faults"
)

// A shortVolume is a volume whose segment writes go through a
// faults.ReadWriter, so that a test can arm the next one to fall
// short: to write part of the record and report an error, the way a
// file write does when the disk fills or the device fails. A short
// write is the fault that leaves a partial record on the log, which a
// write that fails outright (FailWrite) does not.
type shortVolume struct {
	*walstore.MemVolume
	rw faults.ReadWriter
}

func (v *shortVolume) Append(name string) (walstore.Segment, error) {
	seg, err := v.MemVolume.Append(name)
	if err != nil {
		return nil, err
	}
	return shortSegment{seg, v}, nil
}

// A shortSegment writes through its volume's faults.ReadWriter.
type shortSegment struct {
	walstore.Segment
	vol *shortVolume
}

func (s shortSegment) Write(p []byte) (int, error) {
	s.vol.rw.RW = writeOnly{s.Segment}
	return s.vol.rw.Write(p)
}

// writeOnly adapts a segment to the io.ReadWriter faults.ReadWriter
// wraps. Nothing reads through it.
type writeOnly struct{ io.Writer }

func (writeOnly) Read([]byte) (int, error) { return 0, io.EOF }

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

	vol.rw.ShortWrite(3, errDisk)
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
	vol.rw.ShortWrite(2, errDisk)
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
