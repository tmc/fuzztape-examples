package framedstream

import (
	"bytes"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/tmc/fuzztape"
	"github.com/tmc/fuzztape-examples/internal/canarytest"
	"github.com/tmc/fuzztape/corpus"
)

const (
	seedDir  = "testdata/fuzz/FuzzFramedStream"
	seedPath = seedDir + "/short-write"
)

// shortWriteTape is constructed, not found by fuzzing. Op selectors that
// are not 0 use the 8-byte form (4, then a little-endian uint64), so the
// tape does not depend on IntN's small-byte shortcuts.
var shortWriteTape = []byte{
	0, 1, 'A', // append("A")
	4, 3, 0, 0, 0, 0, 0, 0, 0, 1, 1, 0, // flush: ShortWrite(1, io.ErrClosedPipe)
	4, 3, 0, 0, 0, 0, 0, 0, 0, 0, 0, // flush: the retry writes the 2-byte suffix
	4, 6, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, // read: 1-byte chunks, no fault
}

func TestFramedStreamCorpusAudit(t *testing.T) {
	for _, f := range corpus.Audit(t, streamMachine(false), seedDir) {
		t.Errorf("corpus audit: %s", f)
	}
}

func calls(records []fuzztape.Record) []string {
	out := make([]string, len(records))
	for i, r := range records {
		out[i] = r.Name
		if r.Args != "" {
			out[i] += "(" + r.Args + ")"
		}
	}
	return out
}

func TestShortWriteRegression(t *testing.T) {
	seed, err := corpus.ReadFile(seedPath)
	if err != nil || !bytes.Equal(seed, shortWriteTape) {
		t.Fatalf("retained seed %s = %x, %v; want shortWriteTape %x", seedPath, seed, err, shortWriteTape)
	}
	m := streamMachine(false)
	var s *streamState
	init := m.Init
	m.Init = func(t *fuzztape.T) *streamState { s = init(t); return s }
	res := m.Exec(shortWriteTape)
	if res.Failure != nil {
		t.Fatalf("fixed writer failed the seed: %s after op %d: %s", res.Failure.Phase, res.Failure.Op, res.Failure.Message)
	}
	if got, want := calls(res.Records), []string{`append("A")`, "flush", "flush", "read"}; !slices.Equal(got, want) {
		t.Fatalf("seed decodes to %v, want %v", got, want)
	}
	if s.appends != 1 || s.flushes != 2 || s.shortWrites != 1 || s.reads != 1 || s.ref.decoded != 1 {
		t.Fatalf("seed did not exercise append, short write, retry, and decode: appends=%d flushes=%d short_writes=%d reads=%d decoded=%d",
			s.appends, s.flushes, s.shortWrites, s.reads, s.ref.decoded)
	}
	if len(s.w.pending) != 0 || !bytes.Equal(s.io.wire, []byte{0, 1, 'A'}) {
		t.Fatalf("seed left wire=%x pending=%x, want wire=0001%x and nothing pending", s.io.wire, s.w.pending, "A")
	}
	if splits := res.Splits; len(splits) != 5 || splits[4] != len(shortWriteTape) {
		t.Fatalf("seed is not exactly 4 whole ops: splits=%v len=%d", splits, len(shortWriteTape))
	}
}

func TestShortWriteCanary(t *testing.T) {
	const canaryEnv = "FRAMEDSTREAM_CANARY"
	if os.Getenv(canaryEnv) == "discover" {
		canarytest.GuardChildDir(t, canaryEnv, "FuzzFramedStream")
		streamMachine(true).Run(t, 300)
		return
	}

	t.Run("replay", func(t *testing.T) {
		res := canarytest.CheckDual(t, streamMachine(false), streamMachine(true), shortWriteTape, fuzztape.PhaseCheck)
		if got, want := calls(res.Records), []string{`append("A")`, "flush"}; !slices.Equal(got, want) {
			t.Errorf("mutant replay ran %v, want %v", got, want)
		}
		const msg = "byte conservation violated after flush(short_write 1, io: read/write on closed pipe): wire=00 pending=, want wire=00 pending=0141"
		if res.Failure.Op != 1 || res.Failure.Message != msg {
			t.Fatalf("mutant failure = %s after op %d: %s\nwant check after op 1: %s",
				res.Failure.Phase, res.Failure.Op, res.Failure.Message, msg)
		}
	})

	t.Run("discover", func(t *testing.T) {
		data := canarytest.Discover(t, canaryEnv, "discover", "TestShortWriteCanary", "FuzzFramedStream", "-fuzztape.seed=1")
		res := canarytest.CheckDual(t, streamMachine(false), streamMachine(true), data, fuzztape.PhaseApply, fuzztape.PhaseCheck)
		ops := canarytest.OpNames(res)
		t.Logf("mutant discovered and shrunk to %d bytes:\n\t%s", len(data), strings.Join(calls(res.Records), "\n\t"))
		if !canarytest.HasShape(ops, []string{"append", "flush"}, true) {
			t.Errorf("shrunk ops %v lack shape [append, flush]", ops)
		}
		f := res.Failure
		applyErr := f.Phase == fuzztape.PhaseApply && strings.HasPrefix(f.Message, "flush error after flush(")
		lostBytes := f.Phase == fuzztape.PhaseCheck && strings.HasPrefix(f.Message, "byte conservation violated after flush(")
		if f.Op != len(res.Records)-1 || (!applyErr && !lostBytes) {
			t.Errorf("shrunk failure = %s after op %d: %s, want the flush to fail its error or byte-conservation check", f.Phase, f.Op, f.Message)
		}
	})
}
