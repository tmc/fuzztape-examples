package framedstream

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strconv"
	"sync/atomic"
	"testing"

	"github.com/tmc/fuzztape"
	"github.com/tmc/fuzztape/faults"
	"github.com/tmc/fuzztape/stats"
)

const (
	maxOps            = 32
	machineMaxPending = 160 // reachable within Machine.Run's 511-byte tape cap
)

type readFaultKind int

const (
	readOK readFaultKind = iota
	readZero
	readErrZero
	readErrData
)

// readModes names readOp's modes for diagnostics.
var readModes = [...]string{"no fault", "(0, nil)", "(0, closed pipe)", "(n, closed pipe)", "(n, EOF)"}

// endpoint keeps all accepted bytes so the oracle can inspect the wire even
// after reads. Fault decisions are drawn by operations, never by I/O calls.
type endpoint struct {
	wire        []byte
	off         int
	writeLimit  int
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
	return n, nil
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
	last            string // the last operation, for diagnostics
	appends         int
	flushes         int
	shortWrites     int
	fullWithErr     int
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
		s.last = "fail_write"
		applyFailWrite(t, s)
		s.armedWriteErr = io.ErrClosedPipe
	}

	failRead := faults.FailReadOp("fail_read", func(s *streamState) *faults.ReadWriter { return &s.faults }, io.ErrClosedPipe)
	failRead.When = func(s *streamState) bool { return s.armedReadErr == nil }
	applyFailRead := failRead.Apply
	failRead.Apply = func(t *fuzztape.T, s *streamState) {
		s.last = "fail_read"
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
			appendOp,
			{Name: "flush", Weight: 3, Apply: flushOp},
			{Name: "read", Weight: 3, Apply: readOp},
			failWrite,
			failRead,
		},
		Check: checkStream,
	}
}

// appendOp draws up to maxMessage+1 bytes, so one length must be rejected. It
// records the message so that Machine.Exec reports append("A").
var appendOp = func() fuzztape.Op[*streamState] {
	draw := func(t *fuzztape.Tape) []byte { return t.Bytes(maxMessage + 1) }
	render := func(p []byte) string {
		if len(p) > 8 {
			return fmt.Sprintf("%q... (%d bytes)", p[:8], len(p))
		}
		return strconv.Quote(string(p))
	}
	op := fuzztape.NewRecordedOp("append", draw, render, func(t *fuzztape.T, s *streamState, p []byte) {
		s.last = "append(" + render(p) + ")"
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
			s.ref.messages = append(s.ref.messages, bytes.Clone(p))
			s.appends++
		}
		// Queuing must copy the caller's bytes, including on a later retry.
		for i := range p {
			p[i] ^= 0xff
		}
	})
	op.Weight = 3
	return op
}()

// flushOp consumes an armed fail_write error if one is pending. Otherwise it
// draws one of three ways for the next Write to go:
//
//	0: the whole queue reaches the wire.
//	1: faults.ReadWriter.ShortWrite passes a limit-byte prefix to the wire
//	   and returns io.ErrClosedPipe or nil; nil on a short count becomes
//	   io.ErrShortWrite, and a limit past the queue is a whole write
//	   with a trailing error.
//	2: the endpoint itself accepts limit bytes and returns a nil error,
//	   breaking the io.Writer contract, which flush must still survive.
//
// Each flush is an explicit retry opportunity.
func flushOp(t *fuzztape.T, s *streamState) {
	s.flushes++
	s.io.writeLimit = -1
	remaining := len(s.ref.stream) - s.ref.sent
	var n int
	var want error
	if s.armedWriteErr != nil {
		s.last = "flush(armed error)"
		if remaining > 0 {
			want = s.armedWriteErr
			s.armedWriteErr = nil
		}
	} else {
		mode, limit := t.IntN(3), t.IntN(maxMessage+3)
		n = remaining
		switch mode {
		case 0:
			s.last = "flush(full)"
		case 1:
			err := fuzztape.Pick(t.Tape, []error{io.ErrClosedPipe, nil})
			s.last = fmt.Sprintf("flush(short_write %d, %v)", limit, err)
			if remaining > 0 { // an empty flush never calls Write
				s.faults.ShortWrite(limit, err)
			}
			n = min(n, limit)
			want = err
			if err == nil && n < remaining {
				want = io.ErrShortWrite
			}
			if remaining > 0 && err != nil && n == remaining {
				s.fullWithErr++
			}
		case 2:
			s.last = fmt.Sprintf("flush(endpoint %d, nil)", limit)
			s.io.writeLimit = limit
			n = min(n, limit)
			if n == 0 {
				want = io.ErrNoProgress
			} else if n < remaining {
				want = io.ErrShortWrite
			}
		}
		if remaining == 0 {
			n, want = 0, nil
		}
	}
	if n > 0 && n < remaining {
		s.shortWrites++
	}
	if got := s.w.flush(); got != want {
		t.Fatalf("flush error after %s: got %v, want %v", s.last, got, want)
	}
	s.ref.sent += n
}

func readOp(t *fuzztape.T, s *streamState) {
	s.reads++
	var want []byte
	var wantErr error
	if s.armedReadErr != nil {
		s.last = "read(armed error)"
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
		s.last = fmt.Sprintf("read(chunk %d, %s at call %d)", chunk, readModes[mode], after)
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
		t.Fatalf("byte conservation violated after %s: wire=%x pending=%x, want wire=%x pending=%x",
			s.last, s.io.wire, s.w.pending, s.ref.stream[:s.ref.sent], s.ref.stream[s.ref.sent:])
	}
	if s.io.off != s.ref.read || !bytes.Equal(s.r.pending, s.ref.stream[s.ref.decodedBytes:s.ref.read]) {
		t.Fatalf("read progress after %s: offset=%d pending=%x, want offset=%d pending=%x",
			s.last, s.io.off, s.r.pending, s.ref.read, s.ref.stream[s.ref.decodedBytes:s.ref.read])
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

func TestFramedStream(t *testing.T) {
	m := streamMachine(false)
	var rep *stats.Report
	m.Ops, rep = stats.Wrap(m.Ops)
	var pendingFull, shortWrites, fullWithErr, partialReadErr, completeWithErr, multiReadFault atomic.Int64
	init := m.Init
	m.Init = func(t *fuzztape.T) *streamState {
		s := init(t)
		t.Cleanup(func() {
			pendingFull.Add(int64(s.pendingFull))
			shortWrites.Add(int64(s.shortWrites))
			fullWithErr.Add(int64(s.fullWithErr))
			partialReadErr.Add(int64(s.partialReadErr))
			completeWithErr.Add(int64(s.completeWithErr))
			multiReadFault.Add(int64(s.multiReadFault))
		})
		return s
	}
	m.Run(t, 1000)
	rep.Check(t)
	for _, check := range []struct {
		name string
		n    int64
	}{
		{"errPendingFull", pendingFull.Load()},
		{"shortWrites", shortWrites.Load()},
		{"fullWithErr", fullWithErr.Load()},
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
