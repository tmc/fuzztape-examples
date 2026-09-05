package walstore_test

import (
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/tmc/fuzztape/corpus"
	"github.com/tmc/fuzztape/splice"
)

// TestSpliceCorpusTapes crosses the two tapes this package has kept —
// the one saved from the crash machine and the one saved from the
// fault machine — and pins what crossing at op boundaries buys over
// crossing anywhere else.
//
// The byte-level mutator inside go test -fuzz splices bytes without
// knowing what any of them mean. Cutting one tape into another at an
// arbitrary offset lands in the middle of some op's parameters: that
// op's leading bytes are still there, the bytes that would have
// completed it are gone, and it merges with whatever now follows into
// an op nobody chose. Everything after it shifts too. So the input
// that was worth splicing in — the one that crashes, or the one that
// arms a fault at the wrong moment — arrives as something else.
//
// Machine.Splits reports where the ops of a tape actually begin, and
// splice.Cross cuts there. This machine's op selection depends on the
// tape alone — no op has a When gate — so a crossing at boundary k of
// a and boundary l of b decodes to exactly a's first k ops followed
// by b's ops from l on. The test asserts that, and then measures how
// often a cut at a random offset manages the same thing, which is the
// number that says whether the boundaries were worth computing.
//
// Both tapes are read by the store machine here, including the one
// saved from the fault machine, whose ops are different. That is not
// a mistake. A tape is bytes; what they mean depends on the machine
// reading them, and a tape some fuzzer already worked to produce is
// better raw material than a random one, because its bytes are the
// ones that survived somebody's coverage feedback.
//
// Crossings worth keeping go into the seed corpus, where f.Add or
// corpus.Add puts them:
//
//	for _, s := range splice.Cross(a, aSplits, b, bSplits) {
//		f.Add(s)
//	}
func TestSpliceCorpusTapes(t *testing.T) {
	a := readSeed(t, "testdata/fuzz/FuzzStore/fuzztape-dfe855a09949204")
	b := readSeed(t, "testdata/fuzz/FuzzFaultStore/fuzztape-55855e523cb9cf2")
	aSplits, bSplits := storeMachine.Splits(t, a), storeMachine.Splits(t, b)
	aOps, bOps := opNames(storeMachine.Trace(t, a)), opNames(storeMachine.Trace(t, b))
	t.Logf("parent A (%d bytes, %d ops): %s", len(a), len(aOps), strings.Join(aOps, " "))
	t.Logf("parent B (%d bytes, %d ops): %s", len(b), len(bOps), strings.Join(bOps, " "))

	// Every crossing at a pair of boundaries must decode to the two
	// parents' op sequences joined at that pair, with nothing in
	// between mangled.
	// The last entry of Splits is where the tape ran out, not an op
	// boundary: a's final op stopped because there were no bytes
	// left, so grafting b's bytes on there completes an op that a
	// itself left half-drawn, and everything after it shifts. Only
	// the interior boundaries are places a whole op ends.
	shown := false
	for k, i := range aSplits[:len(aSplits)-1] {
		for l, j := range bSplits {
			child := slices.Concat(a[:i], b[j:])
			want := slices.Concat(aOps[:k], bOps[l:])
			got := opNames(storeMachine.Trace(t, child))
			if !slices.Equal(got, want) {
				t.Errorf("cross at a[%d]+b[%d] decoded to %v, want %v", k, l, got, want)
				continue
			}
			// A crossing worth having runs an op somewhere no
			// parent runs it: a sequence that is a prefix of
			// neither parent and a suffix of neither.
			if !shown && k > 0 && l > 0 && l < len(bOps) &&
				!slices.Equal(got, aOps) && !slices.Equal(got, bOps) {
				t.Logf("child A[:%d]+B[%d:] (%d bytes, %d ops): %s", k, l, len(child), len(got), strings.Join(got, " "))
				shown = true
			}
		}
	}
	if !shown {
		t.Error("no crossing of these tapes produced a sequence neither parent has")
	}

	// The null: the same cuts made at offsets chosen without knowing
	// where the ops are. A random cut keeps a's completed ops too —
	// their bytes are untouched — so the ops it loses are the one it
	// cut through and everything b would have contributed after it.
	// The gap between this rate and the 100% above is what Splits is
	// for.
	rng := rand.New(rand.NewPCG(1, 2))
	const trials = 500
	intact := 0
	for range trials {
		i, j := rng.IntN(len(a)+1), rng.IntN(len(b)+1)
		k := completeOps(aSplits, i)
		l := firstOpAt(bSplits, j)
		if l >= len(bOps) {
			continue // b contributes nothing; not a crossing
		}
		got := opNames(storeMachine.Trace(t, slices.Concat(a[:i], b[j:])))
		if slices.Equal(got, slices.Concat(aOps[:k], bOps[l:])) {
			intact++
		}
	}
	t.Logf("random-offset cuts that preserved both parents' op sequences: %d/%d", intact, trials)
	if intact*2 >= trials {
		t.Errorf("random cuts preserved both sequences %d/%d of the time; "+
			"if cutting anywhere works this well, the op boundaries are buying nothing", intact, trials)
	}
}

// completeOps returns the number of ops of a tape wholly contained in
// its first n bytes. A cut before the tape's first op boundary leaves
// no complete op, and not even a complete Init.
func completeOps(splits []int, n int) int {
	for k, off := range splits {
		if off > n {
			return max(k-1, 0)
		}
	}
	return len(splits) - 1
}

// firstOpAt returns the index of the first op of a tape that begins at
// or after byte n: the ops a suffix cut at n still delivers whole.
func firstOpAt(splits []int, n int) int {
	for l, off := range splits {
		if off >= n {
			return l
		}
	}
	return len(splits)
}

// opNames strips the rejection reasons Machine.Trace appends, leaving
// the op names alone. A rejected op is kept: it was selected and it
// consumed its bytes, so it is part of what the tape decodes to.
func opNames(trace []string) []string {
	names := make([]string, len(trace))
	for i, op := range trace {
		names[i], _, _ = strings.Cut(op, " (rejected")
	}
	return names
}

func readSeed(t *testing.T, path string) []byte {
	t.Helper()
	data, err := corpus.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// TestSpliceSeeds is the use the crossings are for: every one of them
// is a valid tape, and the ones that reach somewhere new belong in a
// fuzz target's seeds.
func TestSpliceSeeds(t *testing.T) {
	a := readSeed(t, "testdata/fuzz/FuzzStore/fuzztape-dfe855a09949204")
	b := readSeed(t, "testdata/fuzz/FuzzFaultStore/fuzztape-55855e523cb9cf2")
	seeds := splice.Cross(a, storeMachine.Splits(t, a), b, storeMachine.Splits(t, b))
	if len(seeds) == 0 {
		t.Fatal("Cross produced no seeds")
	}
	lengths := make(map[int]bool)
	for _, s := range seeds {
		lengths[len(opNames(storeMachine.Trace(t, s)))] = true
		storeMachine.Replay(t, s)
	}
	t.Logf("%d crossings, op-sequence lengths %v", len(seeds), slices.Sorted(maps.Keys(lengths)))
}
