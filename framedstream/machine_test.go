package framedstream

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tmc/fuzztape"
	"github.com/tmc/fuzztape/corpus"
	"github.com/tmc/fuzztape/faults"
	"github.com/tmc/fuzztape/stats"
)

const (
	maxOps            = 32
	machineMaxPending = 160 // reachable within Machine.Run's 511-byte tape cap
	seedDir           = "testdata/fuzz/FuzzFramedStream"
	seedPath          = seedDir + "/short-write"
)

type readFaultKind int

const (
	readOK readFaultKind = iota
	readZero
	readErrZero
	readErrData
)

// endpoint keeps all accepted bytes so the oracle can inspect the wire even
// after reads. Fault decisions are drawn by operations, never by I/O calls.
type endpoint struct {
	wire        []byte
	off         int
	writeLimit  int
	writeErr    error
	readChunk   int
	readFault   readFaultKind
	readFaultAt int
	readCalls   int
	readErr     error
}

func (e *endpoint) Write(p []byte) (int, error) {
	n := len(p)
	if e.writeLimit >= 0 {
		n = min(n, e.writeLimit)
	}
	e.wire = append(e.wire, p[:n]...)
	return n, e.writeErr
}

func (e *endpoint) Read(p []byte) (int, error) {
	call := e.readCalls
	e.readCalls++
	faultNow := e.readFault != readOK && call == e.readFaultAt
	if faultNow && e.readFault == readZero {
		e.readFault = readOK
		return 0, nil
	}
	if faultNow && e.readFault == readErrZero {
		err := e.readErr
		e.readFault = readOK
		return 0, err
	}
	if e.off == len(e.wire) {
		return 0, io.EOF
	}
	n := min(len(p), e.readChunk, len(e.wire)-e.off)
	copy(p, e.wire[e.off:e.off+n])
	e.off += n
	if faultNow && e.readFault == readErrData {
		err := e.readErr
		e.readFault = readOK
		return n, err
	}
	return n, nil
}

// reference stores accepted messages and their canonical wire encoding. It
// advances from requested operations, not from the writer's returned counts
// or its queue. Read expectations use known message boundaries, not a second
// incremental frame parser.
type reference struct {
	stream       []byte
	messages     [][]byte
	sent         int
	read         int
	decoded      int
	decodedBytes int
}

type returnedMsg struct {
	got  []byte
	want []byte
}

type streamState struct {
	w               writer
	r               reader
	io              endpoint
	faults          faults.ReadWriter
	armedWriteErr   error
	armedReadErr    error
	ref             reference
	returned        []returnedMsg
	appends         int
	flushes         int
	shortWrites     int
	reads           int
	pendingFull     int
	partialReadErr  int
	completeWithErr int
	multiReadFault  int
}

func streamMachine(mutant bool) fuzztape.Machine[*streamState] {
	failWrite := faults.FailWriteOp("fail_write", func(s *streamState) *faults.ReadWriter { return &s.faults }, io.ErrClosedPipe)
	failWrite.When = func(s *streamState) bool {
		return len(s.ref.stream) > s.ref.sent && s.armedWriteErr == nil
	}
	applyFailWrite := failWrite.Apply
	failWrite.Apply = func(t *fuzztape.T, s *streamState) {
		applyFailWrite(t, s)
		s.armedWriteErr = io.ErrClosedPipe
	}

	failRead := faults.FailReadOp("fail_read", func(s *streamState) *faults.ReadWriter { return &s.faults }, io.ErrClosedPipe)
	failRead.When = func(s *streamState) bool { return s.armedReadErr == nil }
	applyFailRead := failRead.Apply
	failRead.Apply = func(t *fuzztape.T, s *streamState) {
		applyFailRead(t, s)
		s.armedReadErr = io.ErrClosedPipe
	}

	return fuzztape.Machine[*streamState]{
		Name:   "FuzzFramedStream",
		MaxOps: maxOps,
		Init: func(t *fuzztape.T) *streamState {
			s := new(streamState)
			s.faults.RW = &s.io
			s.w = writer{dst: &s.faults, maxPending: machineMaxPending, dropSuffix: mutant}
			s.r.src = &s.faults
			return s
		},
		Ops: []fuzztape.Op[*streamState]{
			{Name: "append", Weight: 3, Apply: appendOp},
			{Name: "flush", Weight: 3, Apply: flushOp},
			{Name: "read", Weight: 3, Apply: readOp},
			failWrite,
			failRead,
		},
		Check: checkStream,
	}
}

func appendOp(t *fuzztape.T, s *streamState) {
	p := t.Bytes(maxMessage + 1) // includes one rejected length
	var want error
	if len(p) > maxMessage {
		want = errMessageTooLarge
	} else if len(s.ref.stream)-s.ref.sent+2+len(p) > s.w.pendingLimit() {
		want = errPendingFull
		s.pendingFull++
	}
	if got := s.w.append(p); got != want {
		t.Fatalf("append error: got %v, want %v", got, want)
	}
	if want == nil {
		// Deliberately independent of the writer's binary encoder.
		s.ref.stream = append(s.ref.stream, byte(len(p)/256), byte(len(p)%256))
		s.ref.stream = append(s.ref.stream, p...)
		message := make([]byte, len(p))
		copy(message, p)
		s.ref.messages = append(s.ref.messages, message)
		s.appends++
	}
	// Queuing must copy the caller's bytes, including on a later retry.
	for i := range p {
		p[i] ^= 0xff
	}
}

// flush modes when no faults.ReadWriter write error is armed: full, short nil,
// short error, zero nil, and full progress with error. Each flush is an
// explicit retry opportunity.
func flushOp(t *fuzztape.T, s *streamState) {
	s.flushes++
	s.io.writeLimit, s.io.writeErr = -1, nil
	remaining := len(s.ref.stream) - s.ref.sent
	var n int
	var want error
	if s.armedWriteErr != nil {
		if remaining > 0 {
			want = s.armedWriteErr
			s.armedWriteErr = nil
		}
	} else {
		mode, limit := t.IntN(5), t.IntN(maxMessage+3)
		n = remaining
		switch mode {
		case 1, 2:
			s.io.writeLimit = limit
			n = min(n, limit)
			if mode == 2 {
				s.io.writeErr, want = io.ErrClosedPipe, io.ErrClosedPipe
			} else if n == 0 && remaining > 0 {
				want = io.ErrNoProgress
			} else if n < remaining {
				want = io.ErrShortWrite
			}
		case 3:
			s.io.writeLimit = 0
			n, want = 0, io.ErrNoProgress
		case 4:
			s.io.writeErr, want = io.ErrClosedPipe, io.ErrClosedPipe
		}
		if remaining == 0 {
			n, want = 0, nil // an empty flush does not call the endpoint
		}
	}
	if n > 0 && n < remaining {
		s.shortWrites++
	}
	if got := s.w.flush(); got != want {
		t.Fatalf("flush error: got %v, want %v", got, want)
	}
	s.ref.sent += n
}

func readOp(t *fuzztape.T, s *streamState) {
	s.reads++
	var want []byte
	var wantErr error
	if s.armedReadErr != nil {
		wantErr = s.armedReadErr
		s.armedReadErr = nil
	} else {
		mode, chunk, after := t.IntN(5), 1+t.IntN(8), t.IntN(4)
		var fault readFaultKind
		var faultErr error
		switch mode {
		case 1:
			fault = readZero
		case 2:
			fault, faultErr = readErrZero, io.ErrClosedPipe
		case 3:
			fault, faultErr = readErrData, io.ErrClosedPipe
		case 4:
			fault, faultErr = readErrData, io.EOF
		}
		s.io.readChunk = chunk
		s.io.readFault = fault
		s.io.readFaultAt = after
		s.io.readErr = faultErr
		s.io.readCalls = 0

		pos := s.ref.read
		headerEnd := s.ref.decodedBytes + 2
		hasMsg := s.ref.decoded < len(s.ref.messages)
		frameEnd := s.ref.decodedBytes
		if hasMsg {
			frameEnd += 2 + len(s.ref.messages[s.ref.decoded])
		}
		for call := 0; ; call++ {
			faultNow := fault != readOK && call == after
			if faultNow && fault == readZero {
				if call > 0 {
					s.multiReadFault++
				}
				wantErr = io.ErrNoProgress
				break
			}
			if faultNow && fault == readErrZero {
				if call > 0 {
					s.multiReadFault++
				}
				wantErr = faultErr
				break
			}
			var ask int
			if pos < headerEnd {
				ask = headerEnd - pos
			} else {
				ask = frameEnd - pos
			}
			avail := s.ref.sent - pos
			if avail == 0 {
				if pos > s.ref.decodedBytes {
					wantErr = io.ErrUnexpectedEOF
				} else {
					wantErr = io.EOF
				}
				break
			}
			n := min(ask, chunk, avail)
			pos += n
			var err error
			if faultNow && fault == readErrData {
				err = faultErr
				if call > 0 {
					s.multiReadFault++
				}
			}
			if hasMsg && pos == frameEnd {
				want = s.ref.messages[s.ref.decoded]
				wantErr = err
				if err != nil {
					s.completeWithErr++
				}
				s.ref.decoded++
				s.ref.decodedBytes = frameEnd
				break
			}
			if err != nil {
				s.partialReadErr++
				if errors.Is(err, io.EOF) && pos > s.ref.decodedBytes {
					wantErr = io.ErrUnexpectedEOF
				} else {
					wantErr = err
				}
				break
			}
		}
		s.ref.read = pos
	}
	got, err := s.r.read()
	if err != wantErr || (got == nil) != (want == nil) || !bytes.Equal(got, want) {
		t.Fatalf("decoded message: got (%q, %v), want (%q, %v)", got, err, want, wantErr)
	}
	if got != nil {
		// Mutating returned bytes must not alias r.pending or wire, and
		// subsequent reads must not overwrite previously returned slices.
		for i := range got {
			got[i] ^= 0xff
		}
		s.returned = append(s.returned, returnedMsg{got: got, want: bytes.Clone(got)})
	}
}

func checkStream(t *fuzztape.T, s *streamState) {
	if !bytes.Equal(s.io.wire, s.ref.stream[:s.ref.sent]) ||
		!bytes.Equal(s.w.pending, s.ref.stream[s.ref.sent:]) {
		t.Fatalf("byte conservation violated: appends=%d flushes=%d short_writes=%d\nwire=%x pending=%x want=%x sent=%d",
			s.appends, s.flushes, s.shortWrites, s.io.wire, s.w.pending, s.ref.stream, s.ref.sent)
	}
	if s.io.off != s.ref.read || !bytes.Equal(s.r.pending, s.ref.stream[s.ref.decodedBytes:s.ref.read]) {
		t.Fatalf("read progress: offset=%d pending=%x, want offset=%d pending=%x",
			s.io.off, s.r.pending, s.ref.read, s.ref.stream[s.ref.decodedBytes:s.ref.read])
	}
	for i, rm := range s.returned {
		if !bytes.Equal(rm.got, rm.want) {
			t.Fatalf("returned message %d aliased: got %x, want %x", i, rm.got, rm.want)
		}
	}
	if len(s.w.pending) > s.w.pendingLimit() || len(s.r.pending) > maxMessage+2 || len(s.io.wire) > maxOps*(maxMessage+2) {
		t.Fatalf("stream exceeds allocation bounds")
	}
}

// This tape is constructed, not a claim of random discovery. It appends "A",
// writes one header byte with an error, retries the suffix, then decodes "A".
var shortWriteTape = []byte{
	0, 1, 'A',
	4, 3, 0, 0, 0, 0, 0, 0, 0, 4, 2, 0, 0, 0, 0, 0, 0, 0, 1,
	4, 3, 0, 0, 0, 0, 0, 0, 0, 0, 0,
	3, 0, 0, 0,
}

func TestFramedStream(t *testing.T) {
	m := streamMachine(false)
	var rep *stats.Report
	m.Ops, rep = stats.Wrap(m.Ops)
	var pendingFull, shortWrites, partialReadErr, completeWithErr, multiReadFault atomic.Int64
	init := m.Init
	m.Init = func(t *fuzztape.T) *streamState {
		s := init(t)
		t.Cleanup(func() {
			pendingFull.Add(int64(s.pendingFull))
			shortWrites.Add(int64(s.shortWrites))
			partialReadErr.Add(int64(s.partialReadErr))
			completeWithErr.Add(int64(s.completeWithErr))
			multiReadFault.Add(int64(s.multiReadFault))
		})
		return s
	}
	m.Run(t, 300)
	rep.Log(t)
	if missing := rep.Missing(); len(missing) > 0 {
		t.Fatalf("ops never executed: %v", missing)
	}
	for _, check := range []struct {
		name string
		n    int64
	}{
		{"errPendingFull", pendingFull.Load()},
		{"shortWrites", shortWrites.Load()},
		{"partialReadErr", partialReadErr.Load()},
		{"completeWithErr", completeWithErr.Load()},
		{"multiReadFault", multiReadFault.Load()},
	} {
		if check.n == 0 {
			t.Errorf("branch %s was never exercised", check.name)
		}
	}
}

func FuzzFramedStream(f *testing.F) {
	streamMachine(false).Fuzz(f)
}

func TestFramedStreamCorpusAudit(t *testing.T) {
	if findings := corpus.Audit(t, streamMachine(false), seedDir); len(findings) > 0 {
		for _, f := range findings {
			t.Errorf("corpus audit: %s", f)
		}
	}
}

func TestShortWriteRegression(t *testing.T) {
	m := streamMachine(false)
	if got, want := m.Trace(t, shortWriteTape), []string{"append", "flush", "flush", "read"}; !slices.Equal(got, want) {
		t.Fatalf("tape operations: got %v, want %v", got, want)
	}
	var state *streamState
	init := m.Init
	m.Init = func(t *fuzztape.T) *streamState { state = init(t); return state }
	if !m.Replay(t, shortWriteTape) {
		return
	}
	if state.appends != 1 || state.flushes != 2 || state.shortWrites != 1 || state.reads != 1 || state.ref.decoded != 1 {
		t.Fatalf("regression did not exercise append, short write, retry, and decode: %+v", state)
	}
	if len(state.w.pending) != 0 || !bytes.Equal(state.io.wire, []byte{0, 1, 'A'}) {
		t.Fatalf("regression did not drain the exact encoded frame")
	}
	seed, err := corpus.ReadFile(seedPath)
	if err != nil || !bytes.Equal(seed, shortWriteTape) {
		t.Fatalf("retained regression tape: got %x, %v", seed, err)
	}
	t.Log("constructed tape: 4 operations, 1 append, 1 short write, 1 retry, 1 decoded message")
}

func setEnv(env []string, key, value string) []string {
	prefix := key + "="
	out := make([]string, 0, len(env)+1)
	for _, entry := range env {
		if !strings.HasPrefix(entry, prefix) {
			out = append(out, entry)
		}
	}
	return append(out, prefix+value)
}

func TestShortWriteCanary(t *testing.T) {
	const canaryEnv = "FRAMEDSTREAM_CANARY"
	switch os.Getenv(canaryEnv) {
	case "replay":
		streamMachine(true).Replay(t, shortWriteTape)
		return
	case "discover":
		m := streamMachine(true)
		m.Name = ""
		m.Run(t, 300)
		return
	}

	t.Run("replay", func(t *testing.T) {
		dir := t.TempDir()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestShortWriteCanary$", "-test.v")
		cmd.Dir = dir
		cmd.Env = setEnv(os.Environ(), canaryEnv, "replay")
		out, err := cmd.CombinedOutput()
		if err == nil || ctx.Err() != nil {
			t.Fatalf("short-write canary did not fail at the oracle: err=%v context=%v\n%s", err, ctx.Err(), out)
		}
		for _, diagnostic := range []string{"byte conservation violated", "appends=1 flushes=1 short_writes=1", "op sequence (2 ops)"} {
			if !bytes.Contains(out, []byte(diagnostic)) {
				t.Fatalf("canary output missing %q:\n%s", diagnostic, out)
			}
		}
		t.Logf("mutant replay rejected by byte-conservation oracle:\n%s", out)
	})

	t.Run("discover", func(t *testing.T) {
		dir := t.TempDir()
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestShortWriteCanary$", "-test.v", "-fuzztape.seed=1")
		cmd.Dir = dir
		cmd.Env = setEnv(os.Environ(), canaryEnv, "discover")
		out, err := cmd.CombinedOutput()
		if err == nil || ctx.Err() != nil {
			t.Fatalf("organic canary did not fail at the oracle: err=%v context=%v\n%s", err, ctx.Err(), out)
		}
		for _, diagnostic := range []string{"byte conservation violated", "fuzztape: shrunk"} {
			if !bytes.Contains(out, []byte(diagnostic)) {
				t.Fatalf("organic canary output missing %q:\n%s", diagnostic, out)
			}
		}
		if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
			t.Errorf("organic canary wrote files to %s: entries=%v err=%v", dir, entries, err)
		}
		t.Logf("mutant organically discovered and shrunk:\n%s", out)
	})
}
