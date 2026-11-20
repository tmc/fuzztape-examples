package boundedrecord

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/tmc/fuzztape"
	"github.com/tmc/fuzztape/budget"
	"github.com/tmc/fuzztape/corpus"
	"github.com/tmc/fuzztape/stats"
)

const (
	maxOps        = 24
	maxFrameBytes = 2 * maxPayload
	allocPerByte  = 16
	allocOverhead = 16384
)

var (
	errInjected   = errors.New("injected read error")
	genPayloadLen = fuzztape.IntRange(0, maxPayload)
	genWireLen    = fuzztape.IntRange(0, 65535)
)

type result struct {
	payload  []byte
	err      error
	consumed int
}

// reference describes one record directly from its bytes. It shares no
// length decoding, reader calls, or allocation path with Read.
func reference(frame []byte) result {
	return referenceAt(frame, 0, len(frame), false)
}

// referenceAt describes one record starting at frame[pos:]. When hasErr is
// true, the underlying reader fails with errInjected after cut bytes total.
func referenceAt(frame []byte, pos, cut int, hasErr bool) result {
	avail := len(frame) - pos
	if hasErr {
		avail = cut - pos
	}
	if avail == 0 {
		if hasErr {
			return result{err: errInjected}
		}
		return result{err: io.EOF}
	}
	if avail == 1 {
		if hasErr {
			return result{err: errInjected, consumed: 1}
		}
		return result{err: io.ErrUnexpectedEOF, consumed: 1}
	}
	n := int(frame[pos])*256 + int(frame[pos+1])
	if n > maxPayload {
		return result{err: errTooLarge, consumed: 2}
	}
	if n > avail-2 {
		if hasErr {
			return result{err: errInjected, consumed: avail}
		}
		return result{err: io.ErrUnexpectedEOF, consumed: avail}
	}
	return result{payload: frame[pos+2 : pos+2+n], consumed: 2 + n}
}

func appendEncodedRecord(dst []byte, n int, seed, step byte) []byte {
	dst = binary.BigEndian.AppendUint16(dst, uint16(n))
	for i := range n {
		dst = append(dst, seed+byte(i)*step)
	}
	return dst
}

type state struct {
	frame         []byte
	decoded       bool
	checkConsumed bool
	got           []result
	want          []result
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
			// This is an end-of-sequence assertion, not an allocator.
			// The protocol check in Read prevents oversized allocations;
			// uint16 bounds even the mutant's requested payload to 65535 bytes.
			budget.Alloc(t, allocPerByte, allocOverhead)
			return new(state)
		},
		// Order and weights are part of the retained tape encoding.
		Ops: []fuzztape.Op[*state]{
			{
				Name: "build",
				Apply: func(t *fuzztape.T, s *state) {
					n := genPayloadLen(t.Tape)
					seed := t.Byte()
					step := t.Byte()
					s.frame = appendEncodedRecord(s.frame[:0], n, seed, step)
					s.decoded = false
				},
			},
			{
				Name: "mutate",
				When: func(s *state) bool { return len(s.frame) >= 2 },
				Apply: func(t *fuzztape.T, s *state) {
					n := uint16(genWireLen(t.Tape))
					binary.BigEndian.PutUint16(s.frame[:2], n)
					s.decoded = false
				},
			},
			{
				Name: "truncate",
				When: func(s *state) bool { return len(s.frame) > 0 },
				Apply: func(t *fuzztape.T, s *state) {
					s.frame = s.frame[:t.IntN(len(s.frame))]
					s.decoded = false
				},
			},
			{
				Name: "append_record",
				When: func(s *state) bool { return len(s.frame) <= maxFrameBytes },
				Apply: func(t *fuzztape.T, s *state) {
					n := genPayloadLen(t.Tape)
					seed := t.Byte()
					step := t.Byte()
					s.frame = appendEncodedRecord(s.frame, n, seed, step)
					s.decoded = false
				},
			},
			{
				Name: "decode",
				Apply: func(t *fuzztape.T, s *state) {
					var (
						base          *bytes.Reader
						r             io.Reader
						checkConsumed bool
						hasErr        bool
						cut           int
					)
					switch t.IntN(4) {
					case 0:
						base = bytes.NewReader(s.frame)
						r = base
						checkConsumed = true
					case 1:
						base = bytes.NewReader(s.frame)
						r = iotest.OneByteReader(base)
						checkConsumed = true
					case 2:
						r = iotest.DataErrReader(bytes.NewReader(s.frame))
					case 3:
						cut = t.IntN(len(s.frame) + 1)
						r = io.MultiReader(bytes.NewReader(s.frame[:cut]), iotest.ErrReader(errInjected))
						hasErr = true
					}
					s.got = s.got[:0]
					s.want = s.want[:0]
					s.checkConsumed = checkConsumed
					pos := 0
					for {
						want := referenceAt(s.frame, pos, cut, hasErr)
						before := 0
						if base != nil {
							before = base.Len()
						}
						payload, err := decode(r)
						consumed := 0
						if base != nil {
							consumed = before - base.Len()
						}
						s.got = append(s.got, result{payload: payload, err: err, consumed: consumed})
						s.want = append(s.want, want)
						pos += want.consumed
						if want.err != nil {
							break
						}
					}
					s.decoded = true
				},
			},
		},
		Check: func(t *fuzztape.T, s *state) {
			if !s.decoded {
				return
			}
			if len(s.got) != len(s.want) {
				t.Fatalf("record count mismatch: got %d, want %d", len(s.got), len(s.want))
			}
			for i := range s.want {
				got, want := s.got[i], s.want[i]
				consumedMismatch := s.checkConsumed && got.consumed != want.consumed
				if !errors.Is(got.err, want.err) || !bytes.Equal(got.payload, want.payload) ||
					consumedMismatch || (got.err != nil && got.payload != nil) {
					t.Fatalf("record oracle mismatch at record %d: frame=%x got=(%x, %v, %d) want=(%x, %v, %d)",
						i, s.frame, got.payload, got.err, got.consumed,
						want.payload, want.err, want.consumed)
				}
			}
		},
	}
}

func TestRecordMachine(t *testing.T) {
	m := machine(false)
	ops, rep := stats.Wrap(m.Ops)
	m.Ops = ops
	m.Run(t, 200)
	rep.Log(t)
	if missing := rep.Missing(); len(missing) > 0 {
		t.Fatalf("unexercised ops: %v", missing)
	}
}

func FuzzRecord(f *testing.F) { machine(false).Fuzz(f) }

func TestRecordCorpusAudit(t *testing.T) {
	dir := filepath.Join("testdata", "fuzz", "FuzzRecord")
	if findings := corpus.Audit(t, machine(false), dir); len(findings) > 0 {
		for _, f := range findings {
			t.Errorf("corpus audit: %s", f)
		}
	}
}

func TestRecordReplay(t *testing.T) {
	m := machine(false)
	for _, tt := range []struct {
		name      string
		wantTrace []string
	}{
		{"length-order", []string{"build", "mutate", "decode"}},
		{"truncation", []string{"build", "decode", "truncate", "decode"}},
		{"multi-record", []string{"build", "append_record", "decode"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			data, err := corpus.ReadFile(filepath.Join("testdata", "fuzz", "FuzzRecord", tt.name))
			if err != nil {
				t.Fatal(err)
			}
			if !m.Replay(t, data) {
				return
			}
			if got := m.Trace(t, data); !reflect.DeepEqual(got, tt.wantTrace) {
				t.Fatalf("trace = %v, want %v", got, tt.wantTrace)
			}
		})
	}
	for _, tt := range []struct {
		name string
		tape []byte
	}{
		// build(255) uses IntN(257)=4+LE(255), seed=0x55, step=0x03, then decode (index 4 -> selector 2), mode 0.
		{"255", []byte{0, 4, 255, 0, 0, 0, 0, 0, 0, 0, 0x55, 0x03, 2, 0}},
		// build(256) uses IntN(257)=2 (n-1), seed=0x55, step=0x03, then decode (index 4 -> selector 2), mode 1 (OneByteReader).
		{"256", []byte{0, 2, 0x55, 0x03, 2, 1}},
	} {
		t.Run("boundary/"+tt.name, func(t *testing.T) {
			if !m.Replay(t, tt.tape) {
				return
			}
			if got := m.Trace(t, tt.tape); !reflect.DeepEqual(got, []string{"build", "decode"}) {
				t.Fatalf("boundary trace = %v", got)
			}
		})
	}
}

func TestRecordAllocationControl(t *testing.T) {
	// Selecting the mutant is harmless for a valid one-byte record.
	tape := []byte{0, 1, 'x', 1, 2, 0}
	if !machine(true).Replay(t, tape) {
		t.Fatalf("benign mutant replay failed")
	}
}

func TestRecordAllocationCanary(t *testing.T) {
	const (
		modeEnv = "BOUNDEDRECORD_ALLOCATION_CANARY"
		seedEnv = "BOUNDEDRECORD_ALLOCATION_SEED_FILE"
	)
	switch os.Getenv(modeEnv) {
	case "replay":
		data, err := corpus.ReadFile(os.Getenv(seedEnv))
		if err != nil {
			t.Fatal(err)
		}
		machine(true).Replay(t, data)
		return
	case "discover":
		m := machine(true)
		m.Name = ""
		m.Run(t, 500)
		return
	case "":
	default:
		t.Fatalf("unknown canary mode %q", os.Getenv(modeEnv))
	}

	seedPath, err := filepath.Abs(filepath.Join("testdata", "fuzz", "FuzzRecord", "length-order"))
	if err != nil {
		t.Fatal(err)
	}

	t.Run("replay", func(t *testing.T) {
		dir := t.TempDir()
		out := runCanaryChild(t, dir, []string{"-test.run=^TestRecordAllocationCanary$", "-test.v"}, map[string]string{
			modeEnv: "replay",
			seedEnv: seedPath,
		})
		for _, want := range []string{
			"budget: ",
			fmt.Sprintf("(%d/byte + %d)", allocPerByte, allocOverhead),
		} {
			if !strings.Contains(out, want) {
				t.Fatalf("replay canary output missing %q:\n%s", want, out)
			}
		}
		if !strings.Contains(normalizedLines(out), "op sequence (3 ops):\nbuild\nmutate\ndecode") {
			t.Fatalf("replay canary did not run the expected operations:\n%s", out)
		}
		if strings.Contains(out, "record oracle mismatch") {
			t.Fatalf("replay canary failed its semantic oracle as well as its budget:\n%s", out)
		}
	})

	t.Run("discover", func(t *testing.T) {
		dir := t.TempDir()
		out := runCanaryChild(t, dir, []string{
			"-test.run=^TestRecordAllocationCanary$",
			"-test.v",
			"-fuzztape.seed=1",
		}, map[string]string{
			modeEnv: "discover",
		})
		for _, want := range []string{
			"budget: ",
			fmt.Sprintf("(%d/byte + %d)", allocPerByte, allocOverhead),
			"fuzztape: shrunk failing input",
		} {
			if !strings.Contains(out, want) {
				t.Fatalf("discover canary output missing %q:\n%s", want, out)
			}
		}
		if !strings.Contains(normalizedLines(out), "op sequence (3 ops):\nbuild\nmutate\ndecode") {
			t.Fatalf("discover canary did not shrink to build/mutate/decode:\n%s", out)
		}
		if strings.Contains(out, "record oracle mismatch") {
			t.Fatalf("discover canary failed its semantic oracle as well as its budget:\n%s", out)
		}
		if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
			t.Fatalf("discover canary left stray files in temp dir: entries=%v err=%v", entries, err)
		}
	})
}

func runCanaryChild(t *testing.T, dir string, args []string, overrides map[string]string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], args...)
	cmd.Dir = dir
	cmd.Env = replaceEnv(os.Environ(), overrides)
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("canary timed out: %v\n%s", ctx.Err(), out)
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 {
		t.Fatalf("canary exit = %v, want exit 1\n%s", err, out)
	}
	return string(out)
}

func replaceEnv(env []string, overrides map[string]string) []string {
	out := make([]string, 0, len(env)+len(overrides))
	for _, entry := range env {
		key, _, _ := strings.Cut(entry, "=")
		if _, drop := overrides[key]; !drop {
			out = append(out, entry)
		}
	}
	for k, v := range overrides {
		out = append(out, k+"="+v)
	}
	return out
}

func normalizedLines(s string) string {
	lines := strings.Split(s, "\n")
	for i := range lines {
		lines[i] = strings.TrimSpace(lines[i])
	}
	return strings.Join(lines, "\n")
}

func TestReference(t *testing.T) {
	for _, tt := range []struct {
		name  string
		frame []byte
		want  result
	}{
		{"eof", nil, result{err: io.EOF}},
		{"header", []byte{0}, result{err: io.ErrUnexpectedEOF, consumed: 1}},
		{"empty", []byte{0, 0}, result{payload: []byte{}, consumed: 2}},
		{"absent body", []byte{0, 1}, result{err: io.ErrUnexpectedEOF, consumed: 2}},
		{"partial body", []byte{0, 2, 'x'}, result{err: io.ErrUnexpectedEOF, consumed: 3}},
		{"oversized", []byte{1, 1}, result{err: errTooLarge, consumed: 2}},
		{"maximum length", []byte{255, 255}, result{err: errTooLarge, consumed: 2}},
		{"trailing", []byte{0, 1, 'x', 'y'}, result{payload: []byte{'x'}, consumed: 3}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := reference(tt.frame)
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("reference(%x) = %+v, want %+v", tt.frame, got, tt.want)
			}
		})
	}
	for _, n := range []int{1, 128, 255, 256} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			frame := append([]byte{byte(n >> 8), byte(n)}, bytes.Repeat([]byte{'x'}, n)...)
			got := reference(frame)
			if got.err != nil || len(got.payload) != n || got.consumed != n+2 {
				t.Fatalf("reference boundary %d = %+v", n, got)
			}
		})
	}
	t.Run("injected_error", func(t *testing.T) {
		if got := referenceAt([]byte{1, 1}, 0, 2, true); got.err != errTooLarge || got.consumed != 2 {
			t.Fatalf("oversized before injected error = %+v, want errTooLarge", got)
		}
		if got := referenceAt([]byte{0, 3, 'a', 'b', 'c'}, 0, 3, true); got.err != errInjected || got.consumed != 3 {
			t.Fatalf("mid-body injected error = %+v, want errInjected", got)
		}
	})
}
