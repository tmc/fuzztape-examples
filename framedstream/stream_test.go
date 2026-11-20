package framedstream

import (
	"bytes"
	"errors"
	"io"
	"testing"

	"github.com/tmc/fuzztape/faults"
)

func TestAppend(t *testing.T) {
	var dst bytes.Buffer
	w := writer{dst: &dst}
	msg := []byte("abc")
	if err := w.append(msg); err != nil {
		t.Fatal(err)
	}
	msg[0] = 'x'
	if err := w.append(nil); err != nil {
		t.Fatal(err)
	}
	want := []byte{0, 3, 'a', 'b', 'c', 0, 0}
	if !bytes.Equal(w.pending, want) {
		t.Fatalf("pending = %x, want %x", w.pending, want)
	}
	if err := w.append(make([]byte, maxMessage+1)); !errors.Is(err, errMessageTooLarge) {
		t.Fatalf("oversize append = %v, want %v", err, errMessageTooLarge)
	}
	if !bytes.Equal(w.pending, want) {
		t.Fatalf("rejected append changed pending to %x", w.pending)
	}
	if err := w.flush(); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(dst.Bytes(), want) {
		t.Fatalf("written = %x, want %x", dst.Bytes(), want)
	}
}

func TestAppendBounds(t *testing.T) {
	var dst bytes.Buffer
	w := writer{dst: &dst}
	if err := w.append(make([]byte, maxMessage)); err != nil {
		t.Fatalf("maximum message: %v", err)
	}
	for range (maxPending - 2 - maxMessage) / 2 {
		if err := w.append(nil); err != nil {
			t.Fatalf("append at %d pending bytes: %v", len(w.pending), err)
		}
	}
	if len(w.pending) != maxPending {
		t.Fatalf("pending length = %d, want %d", len(w.pending), maxPending)
	}
	want := bytes.Clone(w.pending)
	if err := w.append(nil); !errors.Is(err, errPendingFull) {
		t.Fatalf("full append = %v, want %v", err, errPendingFull)
	}
	if !bytes.Equal(w.pending, want) {
		t.Fatal("rejected append changed pending bytes")
	}
	if err := w.flush(); err != nil {
		t.Fatal(err)
	}
	if err := w.append([]byte("retry")); err != nil {
		t.Fatalf("append after flush: %v", err)
	}
}

type testWriterFunc func([]byte) (int, error)

func (f testWriterFunc) Write(p []byte) (int, error) { return f(p) }

func TestFlush(t *testing.T) {
	errWrite := errors.New("write failed")
	frame := []byte{0, 3, 'a', 'b', 'c'}
	for _, tt := range []struct {
		name string
		n    int
		err  error
		want error
	}{
		{"full", len(frame), nil, nil},
		{"full with error", len(frame), errWrite, errWrite},
		{"partial with error", 3, errWrite, errWrite},
		{"partial without error", 3, nil, io.ErrShortWrite},
		{"header split", 1, nil, io.ErrShortWrite},
		{"no progress with error", 0, errWrite, errWrite},
		{"no progress without error", 0, nil, io.ErrNoProgress},
		{"negative count", -1, nil, errInvalidCount},
		{"excess count", len(frame) + 1, nil, errInvalidCount},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var written bytes.Buffer
			calls := 0
			w := writer{pending: bytes.Clone(frame)}
			w.dst = testWriterFunc(func(p []byte) (int, error) {
				calls++
				if calls != 1 {
					return written.Write(p)
				}
				if !bytes.Equal(p, frame) {
					t.Fatalf("Write input = %x, want %x", p, frame)
				}
				if tt.n >= 0 && tt.n <= len(p) {
					written.Write(p[:tt.n])
				}
				return tt.n, tt.err
			})
			if err := w.flush(); !errors.Is(err, tt.want) {
				t.Fatalf("flush = %v, want %v", err, tt.want)
			}
			if calls != 1 {
				t.Fatalf("flush made %d writes, want 1", calls)
			}
			n := tt.n
			if n < 0 || n > len(frame) {
				n = 0
			}
			if !bytes.Equal(w.pending, frame[n:]) {
				t.Fatalf("pending = %x, want %x", w.pending, frame[n:])
			}
			if err := w.flush(); err != nil {
				t.Fatalf("retry: %v", err)
			}
			wantCalls := 2
			if n == len(frame) {
				wantCalls = 1
			}
			if calls != wantCalls {
				t.Errorf("writes after retry = %d, want %d", calls, wantCalls)
			}
			if !bytes.Equal(written.Bytes(), frame) {
				t.Errorf("written after retry = %x, want %x", written.Bytes(), frame)
			}
			if len(w.pending) != 0 {
				t.Errorf("pending after retry = %x, want empty", w.pending)
			}
		})
	}
}

func TestFlushEmpty(t *testing.T) {
	w := writer{dst: testWriterFunc(func([]byte) (int, error) {
		t.Fatal("empty flush called Write")
		return 0, nil
	})}
	if err := w.flush(); err != nil {
		t.Fatal(err)
	}
}

type testReadStep struct {
	data []byte
	err  error
}

type testReader struct {
	t     *testing.T
	steps []testReadStep
	calls int
}

func (r *testReader) Read(p []byte) (int, error) {
	r.t.Helper()
	r.calls++
	if len(r.steps) == 0 {
		return 0, io.EOF
	}
	s := r.steps[0]
	r.steps = r.steps[1:]
	if len(s.data) > len(p) {
		r.t.Fatalf("Read buffer length %d cannot hold scripted step %x", len(p), s.data)
	}
	return copy(p, s.data), s.err
}

func TestRead(t *testing.T) {
	errRead := errors.New("read failed")
	for _, tt := range []struct {
		name    string
		steps   []testReadStep
		want    []byte
		wantErr error
		pending []byte
		calls   int
	}{
		{"empty frame", []testReadStep{{[]byte{0, 0}, nil}}, []byte{}, nil, nil, 1},
		{"maximum frame", []testReadStep{{[]byte{0, maxMessage}, nil}, {bytes.Repeat([]byte{'a'}, maxMessage), nil}}, bytes.Repeat([]byte{'a'}, maxMessage), nil, nil, 2},
		{"byte at a time", []testReadStep{{[]byte{0}, nil}, {[]byte{3}, nil}, {[]byte{'a'}, nil}, {[]byte{'b'}, nil}, {[]byte{'c'}, nil}}, []byte("abc"), nil, nil, 5},
		{"complete with error", []testReadStep{{[]byte{0, 1}, nil}, {[]byte{'a'}, errRead}}, []byte("a"), errRead, nil, 2},
		{"complete with EOF", []testReadStep{{[]byte{0, 1}, nil}, {[]byte{'a'}, io.EOF}}, []byte("a"), io.EOF, nil, 2},
		{"empty with EOF", []testReadStep{{[]byte{0, 0}, io.EOF}}, []byte{}, io.EOF, nil, 1},
		{"empty stream", nil, nil, io.EOF, nil, 1},
		{"partial header EOF", []testReadStep{{[]byte{0}, io.EOF}}, nil, io.ErrUnexpectedEOF, []byte{0}, 1},
		{"partial body EOF", []testReadStep{{[]byte{0, 2}, nil}, {[]byte{'a'}, io.EOF}}, nil, io.ErrUnexpectedEOF, []byte{0, 2, 'a'}, 2},
		{"partial header error", []testReadStep{{[]byte{0}, errRead}}, nil, errRead, []byte{0}, 1},
		{"partial body error", []testReadStep{{[]byte{0, 2}, nil}, {[]byte{'a'}, errRead}}, nil, errRead, []byte{0, 2, 'a'}, 2},
		{"no progress", []testReadStep{{nil, nil}}, nil, io.ErrNoProgress, nil, 1},
		{"partial then no progress", []testReadStep{{[]byte{0}, nil}, {nil, nil}}, nil, io.ErrNoProgress, []byte{0}, 2},
		{"oversize frame", []testReadStep{{[]byte{0, maxMessage + 1}, nil}}, nil, errMessageTooLarge, []byte{0, maxMessage + 1}, 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			src := &testReader{t: t, steps: tt.steps}
			r := reader{src: src}
			got, err := r.read()
			if !errors.Is(err, tt.wantErr) {
				t.Errorf("read error = %v, want %v", err, tt.wantErr)
			}
			if !bytes.Equal(got, tt.want) || (got == nil) != (tt.want == nil) {
				t.Errorf("message = %#v, want %#v", got, tt.want)
			}
			if !bytes.Equal(r.pending, tt.pending) {
				t.Errorf("pending = %x, want %x", r.pending, tt.pending)
			}
			if src.calls != tt.calls {
				t.Errorf("Read calls = %d, want %d", src.calls, tt.calls)
			}
			if errors.Is(tt.wantErr, errMessageTooLarge) {
				if msg, err := r.read(); msg != nil || !errors.Is(err, errMessageTooLarge) {
					t.Errorf("retry invalid frame = %x, %v, want no message and %v", msg, err, errMessageTooLarge)
				}
				if src.calls != tt.calls {
					t.Errorf("invalid frame retry made another Read")
				}
			}
		})
	}
}

func TestReadRetry(t *testing.T) {
	for _, errRead := range []error{io.EOF, errors.New("read failed"), nil} {
		t.Run("error="+errorString(errRead), func(t *testing.T) {
			src := &testReader{t: t, steps: []testReadStep{
				{[]byte{0, 2}, nil}, {[]byte{'a'}, nil}, {nil, errRead}, {[]byte{'b'}, nil},
			}}
			r := reader{src: src}
			if msg, err := r.read(); msg != nil || err == nil {
				t.Fatalf("first read = %x, %v, want no message and an error", msg, err)
			}
			if msg, err := r.read(); !bytes.Equal(msg, []byte("ab")) || err != nil {
				t.Fatalf("retry = %x, %v, want ab and nil", msg, err)
			}
			if src.calls != 4 {
				t.Fatalf("Read calls = %d, want 4", src.calls)
			}
		})
	}
}

func errorString(err error) string {
	if err == nil {
		return "nil"
	}
	return err.Error()
}

func TestReadDoesNotOverread(t *testing.T) {
	src := bytes.NewReader([]byte{0, 1, 'a', 0, 1, 'b'})
	r := reader{src: src}
	first, err := r.read()
	if err != nil || !bytes.Equal(first, []byte("a")) {
		t.Fatalf("first read = %x, %v", first, err)
	}
	if src.Len() != 3 {
		t.Fatalf("remaining source = %d bytes, want 3", src.Len())
	}
	second, err := r.read()
	if err != nil || !bytes.Equal(second, []byte("b")) {
		t.Fatalf("second read = %x, %v", second, err)
	}
	if !bytes.Equal(first, []byte("a")) {
		t.Fatalf("second read changed first message to %x", first)
	}
}

type testReaderFunc func([]byte) (int, error)

func (f testReaderFunc) Read(p []byte) (int, error) { return f(p) }

func TestReadInvalidCount(t *testing.T) {
	for _, n := range []int{-1, 3} {
		r := reader{src: testReaderFunc(func([]byte) (int, error) { return n, nil })}
		if msg, err := r.read(); msg != nil || !errors.Is(err, errInvalidCount) {
			t.Errorf("Read count %d: message = %x, error = %v, want %v", n, msg, err, errInvalidCount)
		}
		if len(r.pending) != 0 {
			t.Errorf("Read count %d: pending = %x, want empty", n, r.pending)
		}
	}
}

func TestFaultReadWriterRetry(t *testing.T) {
	var wire bytes.Buffer
	fault := faults.ReadWriter{RW: &wire}
	w := writer{dst: &fault}
	r := reader{src: &fault}
	if err := w.append([]byte("hello")); err != nil {
		t.Fatal(err)
	}
	errWrite := errors.New("write failed")
	fault.FailWrite(errWrite)
	if err := w.flush(); !errors.Is(err, errWrite) {
		t.Fatalf("faulted flush = %v, want %v", err, errWrite)
	}
	if wire.Len() != 0 || len(w.pending) != 7 {
		t.Fatalf("faulted flush: wire = %x, pending = %x", wire.Bytes(), w.pending)
	}
	if err := w.flush(); err != nil {
		t.Fatalf("retry flush: %v", err)
	}
	errRead := errors.New("read failed")
	fault.FailRead(errRead)
	if msg, err := r.read(); msg != nil || !errors.Is(err, errRead) {
		t.Fatalf("faulted read = %x, %v, want no message and %v", msg, err, errRead)
	}
	if wire.Len() != 7 {
		t.Fatalf("faulted read consumed bytes: wire = %x", wire.Bytes())
	}
	if msg, err := r.read(); !bytes.Equal(msg, []byte("hello")) || err != nil {
		t.Fatalf("retry read = %x, %v, want hello and nil", msg, err)
	}
}

func TestFaultShortWriteRetry(t *testing.T) {
	errWrite := errors.New("write failed")
	frame := []byte{0, 3, 'a', 'b', 'c'}
	for _, tt := range []struct {
		name string
		n    int
		err  error
		want error
	}{
		{"torn header", 1, errWrite, errWrite},
		{"torn body", 3, errWrite, errWrite},
		{"short without error", 3, nil, io.ErrShortWrite},
		{"nothing written", 0, nil, io.ErrShortWrite},
		{"whole with trailing error", len(frame), errWrite, errWrite},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var wire bytes.Buffer
			fault := faults.ReadWriter{RW: &wire}
			w := writer{dst: &fault}
			if err := w.append([]byte("abc")); err != nil {
				t.Fatal(err)
			}
			fault.ShortWrite(tt.n, tt.err)
			if err := w.flush(); !errors.Is(err, tt.want) {
				t.Fatalf("torn flush = %v, want %v", err, tt.want)
			}
			if !bytes.Equal(wire.Bytes(), frame[:tt.n]) || !bytes.Equal(w.pending, frame[tt.n:]) {
				t.Fatalf("torn flush: wire = %x, pending = %x, want %x and %x", wire.Bytes(), w.pending, frame[:tt.n], frame[tt.n:])
			}
			if err := w.flush(); err != nil {
				t.Fatalf("retry flush: %v", err)
			}
			if !bytes.Equal(wire.Bytes(), frame) {
				t.Fatalf("after retry: wire = %x, want %x", wire.Bytes(), frame)
			}
		})
	}
}
