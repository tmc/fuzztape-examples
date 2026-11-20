package boundedrecord

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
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

var errInjected = errors.New("injected read error")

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

// A spec describes a valid record: n payload bytes seed, seed+step,
// seed+2*step, and so on. Synthesizing the payload from two bytes covers
// every length in 0..256 without running the tape dry.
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
)

var genSpec fuzztape.Gen[spec] = func(t *fuzztape.Tape) spec {
	return spec{genPayloadLen(t), t.Byte(), t.Byte()}
}

// readers names the decode op's reader modes, in the order genReader
// selects them.
var readers = [...]string{"bytes", "one-byte", "data-err", "err-after"}

func readerName(i int) string { return readers[i] }

type state struct {
	frame         []byte
	decoded       bool
	checkConsumed bool
	got           []result
	want          []result
}

// when returns op enabled only while cond holds.
func when(cond func(*state) bool, op fuzztape.Op[*state]) fuzztape.Op[*state] {
	op.When = cond
	return op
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
			fuzztape.NewRecordedOp("build", genSpec, spec.String, func(t *fuzztape.T, s *state, r spec) {
				s.frame = r.appendTo(s.frame[:0])
				s.decoded = false
			}),
			when(func(s *state) bool { return len(s.frame) >= 2 },
				fuzztape.NewRecordedOp("mutate", genWireLen, strconv.Itoa, func(t *fuzztape.T, s *state, n int) {
					binary.BigEndian.PutUint16(s.frame[:2], uint16(n))
					s.decoded = false
				})),
			{
				Name: "truncate",
				When: func(s *state) bool { return len(s.frame) > 0 },
				Apply: func(t *fuzztape.T, s *state) {
					s.frame = s.frame[:t.IntN(len(s.frame))]
					s.decoded = false
				},
			},
			when(func(s *state) bool { return len(s.frame) <= maxFrameBytes },
				fuzztape.NewRecordedOp("append_record", genSpec, spec.String, func(t *fuzztape.T, s *state, r spec) {
					s.frame = r.appendTo(s.frame)
					s.decoded = false
				})),
			fuzztape.NewRecordedOp("decode", genReader, readerName, func(t *fuzztape.T, s *state, mode int) {
				var (
					base          *bytes.Reader
					r             io.Reader
					checkConsumed bool
					hasErr        bool
					cut           int
				)
				switch readers[mode] {
				case "bytes":
					base = bytes.NewReader(s.frame)
					r = base
					checkConsumed = true
				case "one-byte":
					base = bytes.NewReader(s.frame)
					r = iotest.OneByteReader(base)
					checkConsumed = true
				case "data-err":
					r = iotest.DataErrReader(bytes.NewReader(s.frame))
				case "err-after":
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
			}),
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

// calls renders an execution's records as name(args) calls, or a bare
// name for an op that records no argument.
func calls(r fuzztape.Result) []string {
	var out []string
	for _, rec := range r.Records {
		if rec.Args == "" {
			out = append(out, rec.Name)
		} else {
			out = append(out, rec.Name+"("+rec.Args+")")
		}
	}
	return out
}

func names(r fuzztape.Result) []string {
	var out []string
	for _, rec := range r.Records {
		out = append(out, rec.Name)
	}
	return out
}

// execState runs data against m and returns the result with the final state.
func execState(m fuzztape.Machine[*state], data []byte) (fuzztape.Result, *state) {
	init := m.Init
	var s *state
	m.Init = func(t *fuzztape.T) *state {
		s = init(t)
		return s
	}
	return m.Exec(data), s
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
	for _, f := range corpus.Audit(t, machine(false), dir) {
		t.Errorf("corpus audit: %s", f)
	}
}

func readSeed(t *testing.T, name string) []byte {
	t.Helper()
	data, err := corpus.ReadFile(filepath.Join("testdata", "fuzz", "FuzzRecord", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// TestRecordReplay pins what each committed seed and boundary tape decodes
// to, arguments included, and that the fixed decoder passes it.
func TestRecordReplay(t *testing.T) {
	for _, tt := range []struct {
		name      string
		tape      []byte // nil means testdata/fuzz/FuzzRecord/name
		wantCalls []string
	}{
		{
			name:      "length-order",
			wantCalls: []string{"build(0, 0x00, 0x00)", "mutate(65535)", "decode(bytes)"},
		},
		{
			name:      "truncation",
			wantCalls: []string{"build(1, 0x78, 0x00)", "decode(bytes)", "truncate", "decode(one-byte)"},
		},
		{
			name:      "multi-record",
			wantCalls: []string{"build(1, 0x61, 0x01)", "append_record(1, 0x62, 0x02)", "decode(one-byte)"},
		},
		// build: IntN(257) byte 4 reads a uint64, 255; then seed and step.
		// decode is op 4, selector byte 2 among the three enabled ops.
		{
			name:      "boundary-255",
			tape:      []byte{0, 4, 255, 0, 0, 0, 0, 0, 0, 0, 0x55, 0x03, 2, 0},
			wantCalls: []string{"build(255, 0x55, 0x03)", "decode(bytes)"},
		},
		// build: IntN(257) byte 2 is n-1, 256.
		{
			name:      "boundary-256",
			tape:      []byte{0, 2, 0x55, 0x03, 2, 1},
			wantCalls: []string{"build(256, 0x55, 0x03)", "decode(one-byte)"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			data := tt.tape
			if data == nil {
				data = readSeed(t, tt.name)
			}
			r := machine(false).Exec(data)
			if r.Failure != nil {
				t.Fatalf("fixed decoder failed %q: %s", calls(r), r.Failure.Message)
			}
			if got := calls(r); !slices.Equal(got, tt.wantCalls) {
				t.Errorf("calls = %q, want %q", got, tt.wantCalls)
			}
		})
	}
}

func TestRecordAllocationControl(t *testing.T) {
	// Selecting the mutant is harmless for a valid one-byte record.
	tape := []byte{0, 1, 'x', 1, 2, 0}
	if r := machine(true).Exec(tape); r.Failure != nil {
		t.Fatalf("benign mutant failed %q: %s", calls(r), r.Failure.Message)
	}
}

const canaryEnv = "BOUNDEDRECORD_ALLOCATION_CANARY"

// TestRecordAllocationCanary checks that budget.Alloc catches the planted
// allocation-before-validation bug: the length-order seed fails against
// the mutant, and a pinned Machine.Run finds and shrinks it from random
// inputs. Only the child process started by the discover subtest runs the
// mutant under Run; the fuzz target always uses the fixed decoder.
func TestRecordAllocationCanary(t *testing.T) {
	if os.Getenv(canaryEnv) == "discover" {
		machine(true).Run(t, 500)
		return
	}

	t.Run("replay", func(t *testing.T) {
		r := checkOverBudget(t, readSeed(t, "length-order"))
		if got, want := names(r), []string{"build", "mutate", "decode"}; !slices.Equal(got, want) {
			t.Errorf("ops = %q, want %q", got, want)
		}
	})

	t.Run("discover", func(t *testing.T) {
		dir := t.TempDir()
		runCanaryChild(t, dir, "-test.run=^TestRecordAllocationCanary$", "-fuzztape.seed=1")
		data := readSavedSeed(t, dir)
		r := checkOverBudget(t, data)
		t.Logf("shrunk to %d bytes: %q: %s", len(data), calls(r), r.Failure.Message)
	})
}

// checkOverBudget checks that data fails the mutant the way the planted
// bug fails: it starts with build, mutate and decode, the last decode
// sees one oversized record, which the semantic oracle accepts because
// the mutant still rejects it, and budget.Alloc's end-of-sequence check
// then fails. Ops after that decode may only replace the frame. The fixed
// decoder must pass the same input. It returns the mutant's result.
func checkOverBudget(t *testing.T, data []byte) fuzztape.Result {
	t.Helper()
	if r := machine(false).Exec(data); r.Failure != nil {
		t.Fatalf("fixed decoder failed %q: %s", calls(r), r.Failure.Message)
	}
	r, s := execState(machine(true), data)
	if r.Failure == nil {
		t.Fatalf("mutant passed: %q", calls(r))
	}
	if r.Failure.Phase != fuzztape.Cleanup {
		t.Fatalf("failure in %s: %s; want budget.Alloc's end-of-sequence check", r.Failure.Phase, r.Failure.Message)
	}
	got := names(r)
	if want := []string{"build", "mutate", "decode"}; len(got) < 3 || !slices.Equal(got[:3], want) {
		t.Errorf("ops = %q, want %q first", got, want)
	}
	if i := slices.Index(got, "decode"); i >= 0 && slices.ContainsFunc(got[i+1:], func(op string) bool { return op != "build" }) {
		t.Errorf("ops = %q, want only build after the decode", got)
	}
	if len(s.want) != 1 || s.want[0].err != errTooLarge {
		t.Errorf("decode = %+v, want one oversized record", s.want)
	}
	return r
}

// readSavedSeed returns the input Machine.Run saved under dir, the child's
// working directory, and checks that the child wrote nothing else.
func readSavedSeed(t *testing.T, dir string) []byte {
	t.Helper()
	var files []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			files = append(files, path)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || filepath.Dir(files[0]) != filepath.Join(dir, "testdata", "fuzz", "FuzzRecord") {
		t.Fatalf("discover canary wrote %q, want one seed in testdata/fuzz/FuzzRecord", files)
	}
	data, err := corpus.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// runCanaryChild reruns this test binary in dir with canaryEnv set to
// discover and requires that it fail as a test.
func runCanaryChild(t *testing.T, dir string, args ...string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), canaryEnv+"=discover")
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("canary timed out: %v\n%s", ctx.Err(), out)
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 {
		t.Fatalf("canary: got %v, want test failure exit 1\n%s", err, out)
	}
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
