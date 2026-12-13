package boundedrecord

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"strconv"
	"testing"
	"testing/iotest"

	"github.com/tmc/fuzztape"
	"github.com/tmc/fuzztape/budget"
	"github.com/tmc/fuzztape/stats"
)

const (
	maxOps        = 24
	maxFrameBytes = 2 * maxPayload

	// Allocation budget for budget.Alloc(t, allocPerByte, allocOverhead).
	//
	// budget.Alloc measures process-wide runtime.MemStats.TotalAlloc between
	// Init and Cleanup. Under Machine.Run, that window includes Read's valid
	// payload allocations (up to maxFrameBytes+2+maxPayload = 770 B per decode)
	// and fuzztape's Run-only choiceLog, span, and valueReuse slices across up
	// to maxOps ops, plus ~20% overhead under -race.
	//
	// Sizing the slope at maxPayload/4 (64 B/tape byte) and the base overhead
	// at maxOps*1024 (24 KiB) gives ~30-40% headroom above the worst-case
	// 24-op -race sequence (~43 KiB on ~700 B tapes) while keeping short-tape
	// ceilings (~25 KiB) far below a 65535-byte oversized payload so the
	// planted-bug canary still trips reliably.
	allocPerByte  = maxPayload / 4
	allocOverhead = maxOps * 1024
)

var errInjected = errors.New("injected read error")

// A spec describes a valid record: n payload bytes seed, seed+step,
// seed+2*step, and so on.
type spec struct {
	n          int
	seed, step byte
}

func (s spec) String() string { return fmt.Sprintf("%d, %#02x, %#02x", s.n, s.seed, s.step) }

func (s spec) appendTo(dst []byte) []byte {
	dst = binary.BigEndian.AppendUint16(dst, uint16(s.n))
	for i := range s.n {
		dst = append(dst, s.seed+byte(i)*s.step)
	}
	return dst
}

var (
	genPayloadLen = fuzztape.IntRange(0, maxPayload)
	genWireLen    = fuzztape.IntRange(0, 65535)
	genReader     = fuzztape.IntRange(0, len(readers)-1)
	genSpec       = func(t *fuzztape.Tape) spec { return spec{genPayloadLen(t), t.Byte(), t.Byte()} }
	readers       = [...]string{"bytes", "one-byte", "data-err", "err-after"}
)

func readerName(i int) string { return readers[i] }

// eofReader returns EOF alongside the last bytes. The frame is already
// in memory, so the allocation budget need not pay for a lookahead buffer.
type eofReader struct{ *bytes.Reader }

func (r eofReader) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	if r.Len() == 0 {
		err = io.EOF
	}
	return n, err
}

type state struct {
	frame   []byte
	lastErr error
}

// Keep replay snapshots independent of the payload size.
func (s *state) String() string {
	return fmt.Sprintf("frame=%d bytes err=%v", len(s.frame), s.lastErr)
}

func when(cond func(*state) bool, op fuzztape.Op[*state]) fuzztape.Op[*state] {
	op.When = cond
	return op
}

// checkDecode drains r with decode and checks the contract directly against
// the raw bytes avail (with hasErr indicating errInjected follows avail).
func checkDecode(t *fuzztape.T, decode func(io.Reader) ([]byte, error), r io.Reader, base *bytes.Reader, avail []byte, hasErr bool) error {
	for pos := 0; ; {
		rem := avail[pos:]
		before := 0
		if base != nil {
			before = base.Len()
		}
		payload, err := decode(r)
		consumed := 0
		if base != nil {
			consumed = before - base.Len()
		}

		// Valid record: 2-byte header declares n <= maxPayload and all n bytes are present.
		if len(rem) >= 2 {
			n := int(binary.BigEndian.Uint16(rem[:2]))
			if n > maxPayload {
				if !errors.Is(err, errTooLarge) || payload != nil {
					t.Fatalf("oversized n=%d: got (%x, %v), want (nil, %v)", n, payload, err, errTooLarge)
				}
				if base != nil && consumed != 2 {
					t.Fatalf("oversized n=%d consumed %d bytes, want 2", n, consumed)
				}
				return err
			}
			if len(rem) >= 2+n {
				if err != nil || !bytes.Equal(payload, rem[2:2+n]) {
					t.Fatalf("valid record len=%d: got (%x, %v), want (%x, nil)", n, payload, err, rem[2:2+n])
				}
				if base != nil && consumed != 2+n {
					t.Fatalf("valid record len=%d consumed %d bytes, want %d", n, consumed, 2+n)
				}
				pos += 2 + n
				continue
			}
		}

		// Incomplete stream or injected error: must fail with nil payload.
		if err == nil || payload != nil {
			t.Fatalf("truncated/error stream (rem=%d, hasErr=%v): got (%x, %v), want (nil, err)", len(rem), hasErr, payload, err)
		}
		if hasErr && !errors.Is(err, errInjected) {
			t.Fatalf("injected error lost: got %v, want %v", err, errInjected)
		}
		if !hasErr && len(rem) == 0 && !errors.Is(err, io.EOF) {
			t.Fatalf("clean EOF: got %v, want io.EOF", err)
		}
		if !hasErr && len(rem) > 0 && !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Fatalf("truncated record (rem=%d): got %v, want io.ErrUnexpectedEOF", len(rem), err)
		}
		return err
	}
}

func machine(lateCheck bool) fuzztape.Machine[*state] {
	decode := Read
	if lateCheck {
		decode = func(r io.Reader) ([]byte, error) { return read(r, true) }
	}
	return fuzztape.Machine[*state]{
		Name:   "FuzzRecord",
		MaxOps: maxOps,
		Init: func(t *fuzztape.T) *state {
			budget.Alloc(t, allocPerByte, allocOverhead)
			return new(state)
		},
		// Order and weights are part of the retained tape encoding.
		Ops: []fuzztape.Op[*state]{
			fuzztape.NewRecordedOp("build", genSpec, spec.String, func(t *fuzztape.T, s *state, r spec) {
				s.frame = r.appendTo(s.frame[:0])
			}),
			when(func(s *state) bool { return len(s.frame) >= 2 },
				fuzztape.NewRecordedOp("mutate", genWireLen, strconv.Itoa, func(t *fuzztape.T, s *state, n int) {
					binary.BigEndian.PutUint16(s.frame[:2], uint16(n))
				})),
			{
				Name:  "truncate",
				When:  func(s *state) bool { return len(s.frame) > 0 },
				Apply: func(t *fuzztape.T, s *state) { s.frame = s.frame[:t.IntN(len(s.frame))] },
			},
			when(func(s *state) bool { return len(s.frame) <= maxFrameBytes },
				fuzztape.NewRecordedOp("append_record", genSpec, spec.String, func(t *fuzztape.T, s *state, r spec) {
					s.frame = r.appendTo(s.frame)
				})),
			fuzztape.NewRecordedOp("decode", genReader, readerName, func(t *fuzztape.T, s *state, mode int) {
				var base *bytes.Reader
				var r io.Reader
				avail := s.frame
				hasErr := false
				switch readers[mode] {
				case "bytes":
					base = bytes.NewReader(s.frame)
					r = base
				case "one-byte":
					base = bytes.NewReader(s.frame)
					r = iotest.OneByteReader(base)
				case "data-err":
					base = bytes.NewReader(s.frame)
					r = eofReader{base}
				case "err-after":
					cut := t.IntN(len(s.frame) + 1)
					avail = s.frame[:cut]
					r = io.MultiReader(bytes.NewReader(avail), iotest.ErrReader(errInjected))
					hasErr = true
				}
				s.lastErr = checkDecode(t, decode, r, base, avail, hasErr)
			}),
		},
	}
}

func TestRecordMachine(t *testing.T) {
	m := machine(false)
	ops, rep := stats.Wrap(m.Ops)
	m.Ops = ops
	m.Run(t, 200)
	rep.Check(t)
}

func FuzzRecord(f *testing.F) { machine(false).Fuzz(f) }
