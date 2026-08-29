package ccoverexample

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/tmc/ftusageexample/ccoverexample/internal/ccover"
	"github.com/tmc/fuzztape"
)

// Discovering the planted canary is a rare all-or-nothing event, so a single
// 30s arm reports one bit. Ladder height is the graded form of the same
// question: how far up the C-only state sequence did any retained input get?
// It has a value for every arm, including the arms that find nothing.
//
// The measurement runs after fuzzing, over a corpus directory, and never
// participates in feedback.
var ladder = fuzztape.Machine[*machineState]{
	Init: func(t *fuzztape.T) *machineState {
		ccover.Reset()
		return new(machineState)
	},
	Ops: []fuzztape.Op[*machineState]{
		{Name: "step", Apply: func(t *fuzztape.T, _ *machineState) {
			ccover.Step(t.Tape.Byte())
		}},
	},
	// Check runs after every applied op, so this records the high-water phase
	// without adding a branch to the C machine. It never fails: a corpus that
	// contains the canary must still be measurable.
	Check: func(t *fuzztape.T, _ *machineState) {
		if p := ccover.Phase(); p > reached {
			reached = p
		}
	},
	MaxOps: 8,
}

var reached int

// TestCorpusLadderHeight reports the deepest C state reached by any input in
// CCOVER_CORPUS_DIR. It skips when that variable is unset, so an ordinary
// go test run is unaffected.
func TestCorpusLadderHeight(t *testing.T) {
	dir := os.Getenv("CCOVER_CORPUS_DIR")
	if dir == "" {
		t.Skip("CCOVER_CORPUS_DIR not set")
	}
	entries, err := filepath.Glob(filepath.Join(dir, "*"))
	if err != nil {
		t.Fatal(err)
	}
	best, counted := 0, 0
	for _, path := range entries {
		data, err := readCorpusFile(path)
		if err != nil {
			t.Logf("skipping %s: %v", filepath.Base(path), err)
			continue
		}
		reached = 0
		ladder.Replay(t, data)
		counted++
		if reached > best {
			best = reached
		}
	}
	// The canary sits one transition above phase 4, so a corpus that reached
	// phase 4 held a fully staged and revoked capability.
	t.Logf("ladder entries=%d max_phase=%d", counted, best)
}

// readCorpusFile parses the one-value corpus format that go test -fuzz writes.
func readCorpusFile(path string) ([]byte, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	if len(lines) != 2 || strings.TrimSpace(lines[0]) != "go test fuzz v1" {
		return nil, fmt.Errorf("not a corpus file holding one []byte")
	}
	v, ok := strings.CutPrefix(strings.TrimSpace(lines[1]), "[]byte(")
	if !ok {
		return nil, fmt.Errorf("corpus value is not a []byte")
	}
	v, ok = strings.CutSuffix(v, ")")
	if !ok {
		return nil, fmt.Errorf("malformed corpus value")
	}
	s, err := strconv.Unquote(v)
	if err != nil {
		return nil, err
	}
	return []byte(s), nil
}
