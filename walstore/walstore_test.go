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
