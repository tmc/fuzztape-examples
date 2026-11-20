package boundedrecord

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"testing"
	"testing/iotest"
)

func TestReadLengths(t *testing.T) {
	for _, n := range []uint16{0, 1, 255, 256, 257, 65535} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			payload := []byte("unread")
			if n <= 256 {
				payload = bytes.Repeat([]byte{'x'}, int(n))
			}
			wire := binary.BigEndian.AppendUint16(nil, n)
			wire = append(wire, payload...)
			r := bytes.NewReader(wire)
			got, err := Read(r)
			if n > 256 {
				if !errors.Is(err, errTooLarge) {
					t.Fatalf("Read: got error %v, want %v", err, errTooLarge)
				}
				if got != nil {
					t.Fatalf("Read: got payload %q on error", got)
				}
				if r.Len() != len(payload) {
					t.Fatalf("Read: consumed oversized payload: %d bytes remain, want %d", r.Len(), len(payload))
				}
				return
			}
			if err != nil {
				t.Fatalf("Read: %v", err)
			}
			if !bytes.Equal(got, payload) {
				t.Fatalf("Read: got payload %q, want %q", got, payload)
			}
			if r.Len() != 0 {
				t.Fatalf("Read: %d bytes remain", r.Len())
			}
		})
	}
}

func TestReadShortHeader(t *testing.T) {
	for _, tt := range []struct {
		name  string
		input []byte
		want  error
	}{
		{"empty", nil, io.EOF},
		{"one byte", []byte{0}, io.ErrUnexpectedEOF},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Read(bytes.NewReader(tt.input))
			if !errors.Is(err, tt.want) {
				t.Fatalf("Read: got error %v, want %v", err, tt.want)
			}
			if got != nil {
				t.Fatalf("Read: got payload %q on error", got)
			}
		})
	}
}

func TestReadTruncatedBody(t *testing.T) {
	for _, n := range []uint16{1, 16, 255, 256} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			for have := 0; have < int(n); have++ {
				wire := binary.BigEndian.AppendUint16(nil, n)
				wire = append(wire, bytes.Repeat([]byte{'x'}, have)...)
				got, err := Read(bytes.NewReader(wire))
				if !errors.Is(err, io.ErrUnexpectedEOF) {
					t.Fatalf("Read with %d body bytes: got error %v, want %v", have, err, io.ErrUnexpectedEOF)
				}
				if got != nil {
					t.Fatalf("Read with %d body bytes: got payload %q on error", have, got)
				}
			}
		})
	}
}

func TestReadReaderBehavior(t *testing.T) {
	for _, tt := range []struct {
		name string
		wrap func(io.Reader) io.Reader
	}{
		{"one byte", iotest.OneByteReader},
		{"data and EOF", iotest.DataErrReader},
	} {
		t.Run(tt.name, func(t *testing.T) {
			want := bytes.Repeat([]byte{'x'}, 256)
			wire := binary.BigEndian.AppendUint16(nil, uint16(len(want)))
			wire = append(wire, want...)
			got, err := Read(tt.wrap(bytes.NewReader(wire)))
			if err != nil {
				t.Fatalf("Read: %v", err)
			}
			if !bytes.Equal(got, want) {
				t.Fatalf("Read: got payload %q, want %q", got, want)
			}
		})
	}
}

func TestReadErrors(t *testing.T) {
	want := errors.New("reader failure")
	for _, tt := range []struct {
		name   string
		prefix []byte
	}{
		{"before header", nil},
		{"partial header", []byte{0}},
		{"before body", []byte{0, 3}},
		{"partial body", []byte{0, 3, 'a'}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := io.MultiReader(bytes.NewReader(tt.prefix), iotest.ErrReader(want))
			got, err := Read(r)
			if !errors.Is(err, want) {
				t.Fatalf("Read: got error %v, want %v", err, want)
			}
			if got != nil {
				t.Fatalf("Read: got payload %q on error", got)
			}
		})
	}
}

func TestReadStream(t *testing.T) {
	want := []string{"", "one", "two"}
	var wire []byte
	for _, s := range want {
		wire = binary.BigEndian.AppendUint16(wire, uint16(len(s)))
		wire = append(wire, s...)
	}
	wire = append(wire, 0xaa)
	r := bytes.NewReader(wire)
	remaining := len(wire)
	for i, s := range want {
		got, err := Read(r)
		if err != nil {
			t.Fatalf("Read record %d: %v", i, err)
		}
		if string(got) != s {
			t.Fatalf("Read record %d: got %q, want %q", i, got, s)
		}
		remaining -= 2 + len(s)
		if r.Len() != remaining {
			t.Fatalf("Read record %d: %d bytes remain, want %d", i, r.Len(), remaining)
		}
	}
	got, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, []byte{0xaa}) {
		t.Fatalf("trailing bytes: got %x, want aa", got)
	}
}
