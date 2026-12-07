package ccoverexample

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/tmc/fuzztape"
	"github.com/tmc/fuzztape-examples/ccoverexample/internal/ccover"
	"github.com/tmc/fuzztape/corpus"
)

// Discovering the planted canary is a rare all-or-nothing event, so a single
// arm reports one bit. Ladder height is the graded form of the same
// question: how far up the C-only state sequence did any retained input get?
// It has a value for every arm, including the arms that find nothing.
//
// The measurement runs after fuzzing, over a corpus directory, and never
// participates in feedback.
var ladder = fuzztape.Machine[pair]{
	Init: initPair,
	Ops:  machine.Ops,
	// Check runs after every applied op, so this records the high-water phase
	// without adding a branch to the C machine. It never fails, and inputs
	// run through Exec, so a corpus that contains the canary is still
	// measurable.
	Check: func(t *fuzztape.T, _ pair) {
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
		data, err := corpus.ReadFile(path)
		if err != nil {
			t.Logf("skipping %v", err)
			continue
		}
		reached = 0
		ladder.Exec(data)
		counted++
		if reached > best {
			best = reached
		}
	}
	// The canary sits one transition above phase 4, so a corpus that reached
	// phase 4 held a fully staged and revoked capability.
	t.Logf("ladder entries=%d max_phase=%d", counted, best)
}
