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

// TestSpliceCorpusTapes crosses the two tapes this package keeps — the
// one saved from the crash machine and the one saved from the fault
// machine — and pins what crossing at op boundaries buys over crossing
// at arbitrary offsets.
//
// Machine.Splits reports where the ops of a tape actually begin, and
// splice.Cross cuts there. Because delete_live uses OpOver (which has a
// When gate), b's suffix decodes identically after the cut only when
// the state lines up, but a's prefix aOps[:k] is always preserved
// intact at every interior op boundary. Random-offset cuts frequently
// land inside an op and corrupt both the boundary op and what follows.
func TestSpliceCorpusTapes(t *testing.T) {
	a := firstSeed(t, "testdata/fuzz/FuzzStore")
	b := firstSeed(t, "testdata/fuzz/FuzzFaultStore")
	aSplits, bSplits := storeMachine.Splits(t, a), storeMachine.Splits(t, b)
	aOps, bOps := opNames(storeMachine.Trace(t, a)), opNames(storeMachine.Trace(t, b))
	t.Logf("parent A (%d bytes, %d ops): %s", len(a), len(aOps), strings.Join(aOps, " "))
	t.Logf("parent B (%d bytes, %d ops): %s", len(b), len(bOps), strings.Join(bOps, " "))

	// Every crossing at an interior boundary of a must preserve a's
	// first k ops exactly, without mangling the op at the cut.
	shown := false
	boundaryBoth := 0
	boundaryTotal := 0
	for k, i := range aSplits[:len(aSplits)-1] {
		for l, j := range bSplits {
			if l >= len(bOps) {
				continue
			}
			boundaryTotal++
			child := slices.Concat(a[:i], b[j:])
			got := opNames(storeMachine.Trace(t, child))
			if len(got) < k || !slices.Equal(got[:k], aOps[:k]) {
				t.Errorf("cross at a[%d]+b[%d] did not preserve prefix %v: got %v", k, l, aOps[:k], got)
				continue
			}
			if slices.Equal(got, slices.Concat(aOps[:k], bOps[l:])) {
				boundaryBoth++
			}
			if !shown && k > 0 && l > 0 &&
				!slices.Equal(got, aOps) && !slices.Equal(got, bOps) {
				t.Logf("child A[:%d]+B[%d:] (%d bytes, %d ops): %s", k, l, len(child), len(got), strings.Join(got, " "))
				shown = true
			}
		}
	}
	if !shown {
		t.Error("no crossing of these tapes produced a sequence neither parent has")
	}

	// Compare against random-offset cuts: cutting at arbitrary bytes
	// lands inside op parameters and breaks a's prefix or shifts b.
	rng := rand.New(rand.NewPCG(1, 2))
	const trials = 500
	randomBoth := 0
	randomTotal := 0
	for range trials {
		i, j := rng.IntN(len(a)+1), rng.IntN(len(b)+1)
		k := completeOps(aSplits, i)
		l := firstOpAt(bSplits, j)
		if l >= len(bOps) {
			continue
		}
		randomTotal++
		got := opNames(storeMachine.Trace(t, slices.Concat(a[:i], b[j:])))
		if slices.Equal(got, slices.Concat(aOps[:k], bOps[l:])) {
			randomBoth++
		}
	}
	t.Logf("exact prefix+suffix preservation: boundary=%d/%d random=%d/%d",
		boundaryBoth, boundaryTotal, randomBoth, randomTotal)
	if boundaryTotal > 0 && randomTotal > 0 && boundaryBoth*randomTotal <= randomBoth*boundaryTotal {
		t.Errorf("boundary cuts (%d/%d) did not outperform random cuts (%d/%d)",
			boundaryBoth, boundaryTotal, randomBoth, randomTotal)
	}
}

func completeOps(splits []int, n int) int {
	for k, off := range splits {
		if off > n {
			return max(k-1, 0)
		}
	}
	return len(splits) - 1
}

func firstOpAt(splits []int, n int) int {
	for l, off := range splits {
		if off >= n {
			return l
		}
	}
	return len(splits)
}

func opNames(trace []string) []string {
	names := make([]string, len(trace))
	for i, op := range trace {
		names[i], _, _ = strings.Cut(op, " (rejected")
	}
	return names
}

func firstSeed(t *testing.T, dir string) []byte {
	t.Helper()
	seeds, err := corpus.Seeds(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(seeds) == 0 {
		t.Fatalf("no seeds found in %s", dir)
	}
	return seeds[0]
}

// TestSpliceSeeds verifies that every crossing produced by splice.Cross
// is a valid tape that replays cleanly against storeMachine.
func TestSpliceSeeds(t *testing.T) {
	a := firstSeed(t, "testdata/fuzz/FuzzStore")
	b := firstSeed(t, "testdata/fuzz/FuzzFaultStore")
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
