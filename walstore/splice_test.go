package walstore_test

import (
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/tmc/fuzztape-examples/internal/canarytest"
	"github.com/tmc/fuzztape/corpus"
	"github.com/tmc/fuzztape/splice"
)

// TestSpliceCorpusTapes crosses the two tapes this package keeps — the
// one saved from the crash machine and the one saved from the fault
// machine, both decoded here by storeMachine — and pins what crossing
// at op boundaries buys over crossing at arbitrary offsets.
//
// Machine.Exec reports where the ops of a tape begin in Result.Splits, and
// splice.Cross cuts there. A cut at the start of a's op k keeps a's
// first k ops intact. Whether b's suffix then decodes as it did in b
// depends on the state a's prefix leaves (delete_live's When gate sees
// different keys), but it often does. A cut at a random offset lands
// inside an op and garbles that op and everything after it.
//
// Splits ends with a terminal offset only when the tape ended on an op
// boundary. A tape that ran out inside its last op has none: bytes
// appended there would be read by that op, so it is not a place to
// graft.
func TestSpliceCorpusTapes(t *testing.T) {
	a := firstSeed(t, "testdata/fuzz/FuzzStore")
	b := firstSeed(t, "testdata/fuzz/FuzzFaultStore")
	aRes, bRes := canarytest.Exec(t, storeMachine, a), canarytest.Exec(t, storeMachine, b)
	aSplits, bSplits := aRes.Splits, bRes.Splits
	aOps, bOps := canarytest.OpNames(aRes), canarytest.OpNames(bRes)
	t.Logf("parent A (%d bytes, %d ops, splits %v): %s", len(a), len(aOps), aSplits, strings.Join(aOps, " "))
	t.Logf("parent B (%d bytes, %d ops, splits %v): %s", len(b), len(bOps), bSplits, strings.Join(bOps, " "))
	for _, p := range []struct {
		splits []int
		ops    []string
	}{{aSplits, aOps}, {bSplits, bOps}} {
		if n := len(p.splits); n != len(p.ops) && n != len(p.ops)+1 {
			t.Fatalf("%d splits for %d ops, want one per op and at most one terminal offset", n, len(p.ops))
		}
	}

	// Every crossing at a boundary of a must preserve a's first k ops
	// exactly, without mangling the op at the cut.
	shown := false
	boundaryBoth, boundaryTotal := 0, 0
	for k, i := range aSplits {
		for l, j := range bSplits[:len(bOps)] {
			boundaryTotal++
			child := slices.Concat(a[:i], b[j:])
			got := canarytest.OpNames(canarytest.Exec(t, storeMachine, child))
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

	// Compare against random-offset cuts, counted the same way: the
	// whole ops of a before the cut, then b's ops from the first one
	// starting at or after it.
	rng := rand.New(rand.NewPCG(1, 2))
	randomBoth, randomTotal := 0, 0
	for range 500 {
		i, j := rng.IntN(len(a)+1), rng.IntN(len(b)+1)
		k, l := completeOps(aSplits, i), firstOpAt(bSplits, j)
		if l >= len(bOps) {
			continue
		}
		randomTotal++
		got := canarytest.OpNames(canarytest.Exec(t, storeMachine, slices.Concat(a[:i], b[j:])))
		if slices.Equal(got, slices.Concat(aOps[:k], bOps[l:])) {
			randomBoth++
		}
	}
	t.Logf("exact prefix+suffix preservation: boundary=%d/%d random=%d/%d",
		boundaryBoth, boundaryTotal, randomBoth, randomTotal)
	if randomTotal == 0 || boundaryBoth*randomTotal <= randomBoth*boundaryTotal {
		t.Errorf("boundary cuts (%d/%d) did not outperform random cuts (%d/%d)",
			boundaryBoth, boundaryTotal, randomBoth, randomTotal)
	}
}

// completeOps returns how many ops lie wholly within the first n bytes
// of a tape. Op k ends where op k+1 begins; a last op with no terminal
// offset after it ran out of tape and is never complete.
func completeOps(splits []int, n int) int {
	k := 0
	for k+1 < len(splits) && splits[k+1] <= n {
		k++
	}
	return k
}

// firstOpAt returns the index of the first op starting at or after
// byte n of a tape.
func firstOpAt(splits []int, n int) int {
	for l, off := range splits {
		if off >= n {
			return l
		}
	}
	return len(splits)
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

// TestSpliceSeeds checks that every crossing splice.Cross produces is
// an input the fixed store passes.
func TestSpliceSeeds(t *testing.T) {
	a := firstSeed(t, "testdata/fuzz/FuzzStore")
	b := firstSeed(t, "testdata/fuzz/FuzzFaultStore")
	seeds := splice.Cross(a, canarytest.Exec(t, storeMachine, a).Splits, b, canarytest.Exec(t, storeMachine, b).Splits)
	if len(seeds) == 0 {
		t.Fatal("Cross produced no seeds")
	}
	lengths := make(map[int]bool)
	for _, s := range seeds {
		res := canarytest.Exec(t, storeMachine, s)
		if f := res.Failure; f != nil {
			t.Errorf("crossing %q fails: %s: %s", s, f.Phase, f.Message)
		}
		lengths[len(res.Records)] = true
	}
	t.Logf("%d crossings, op-sequence lengths %v", len(seeds), slices.Sorted(maps.Keys(lengths)))
}
