package walstore

import (
	"maps"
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
