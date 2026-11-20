package walstore_test

import (
	"encoding/binary"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/tmc/ftusageexample/walstore"
	"github.com/tmc/fuzztape"
	"github.com/tmc/fuzztape/budget"
)

const canaryEnv = "WALSTORE_CANARY"

// runCanaryChild executes the named test in a subprocess with
// WALSTORE_CANARY set and cmd.Dir pointed at t.TempDir() so failing
// canaries never write corpus files into the repository.
func runCanaryChild(t *testing.T, testName, bug string) (string, error) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^"+testName+"$", "-test.v")
	cmd.Dir = t.TempDir()
	cmd.Env = append(os.Environ(), canaryEnv+"="+bug)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func assertCanaryFailed(t *testing.T, out string, err error, wants ...string) {
	t.Helper()
	if err == nil {
		t.Fatalf("canary unexpectedly passed; output:\n%s", out)
	}
	for _, want := range wants {
		if !strings.Contains(out, want) {
			t.Errorf("canary output missing %q; output:\n%s", want, out)
		}
	}
}

// TestCanarySkipTailTruncate proves that storeMachine catches Bug 1:
// skipping tail truncation of a torn record in Open leaves later
// acknowledged writes unreachable.
func TestCanarySkipTailTruncate(t *testing.T) {
	if os.Getenv(canaryEnv) == "skip-tail-truncate" {
		defer walstore.SetBugForTest("skip-tail-truncate")()
		m := storeMachine
		m.Name = ""
		m.Run(t, 2000)
		return
	}
	out, err := runCanaryChild(t, "TestCanarySkipTailTruncate", "skip-tail-truncate")
	assertCanaryFailed(t, out, err, "op sequence", "shrunk failing input")
}

// TestCanarySkipRollSync proves that storeMachine closes P12: skipping
// Sync() in Store.roll() is caught by whole-volume crash truncation.
func TestCanarySkipRollSync(t *testing.T) {
	if os.Getenv(canaryEnv) == "skip-roll-sync" {
		defer walstore.SetBugForTest("skip-roll-sync")()
		m := storeMachine
		m.Name = ""
		m.Run(t, 2000)
		return
	}
	out, err := runCanaryChild(t, "TestCanarySkipRollSync", "skip-roll-sync")
	assertCanaryFailed(t, out, err, "op sequence", "shrunk failing input")
}

// TestCanarySkipShortRepair proves that faultMachine catches Bug 2:
// skipping repair() on a short write strands partial record bytes in
// the middle of the log and loses later acknowledged records on reopen.
func TestCanarySkipShortRepair(t *testing.T) {
	if os.Getenv(canaryEnv) == "skip-short-repair" {
		defer walstore.SetBugForTest("skip-short-repair")()
		m := faultMachine()
		m.Name = ""
		m.Run(t, 1000)
		return
	}
	out, err := runCanaryChild(t, "TestCanarySkipShortRepair", "skip-short-repair")
	assertCanaryFailed(t, out, err, "op sequence", "shrunk failing input")
}

// allocMachine exercises walstore.Open over small segments whose raw
// headers may declare huge key/value varint lengths, paired with
// budget.Alloc to verify the decoder never allocates unboundedly from
// untrusted lengths.
func allocMachine() fuzztape.Machine[*walstore.MemVolume] {
	return fuzztape.Machine[*walstore.MemVolume]{
		Name:   "",
		MaxOps: 12,
		Init: func(t *fuzztape.T) *walstore.MemVolume {
			// Leave ample headroom for bufio.NewReader (4 KiB/Open) and
			// -race overhead while still rejecting a 1 MiB rogue alloc.
			budget.Alloc(t, 128, 256<<10)
			return new(walstore.MemVolume)
		},
		Ops: []fuzztape.Op[*walstore.MemVolume]{
			{
				Name: "write_huge_header",
				Apply: func(t *fuzztape.T, vol *walstore.MemVolume) {
					seg, err := vol.Append("seg-000000.log")
					if err != nil {
						t.Fatalf("append: %v", err)
					}
					defer seg.Close()
					lengths := []uint64{1 << 20, 2 << 20}
					kl := fuzztape.Pick(t.Tape, lengths)
					vl := fuzztape.Pick(t.Tape, []uint64{0, 1 << 20})
					buf := []byte{1} // kindSet
					buf = binary.AppendUvarint(buf, kl)
					buf = binary.AppendUvarint(buf, vl)
					buf = append(buf, 0, 0, 0, 0)
					if _, err := seg.Write(buf); err != nil {
						t.Fatalf("write: %v", err)
					}
				},
			},
			{
				Name: "open",
				Apply: func(t *fuzztape.T, vol *walstore.MemVolume) {
					s, err := walstore.Open(vol, &walstore.Options{SegmentSize: 64})
					if err == nil {
						s.Close()
					}
				},
			},
		},
	}
}

func TestRecordAllocBudget(t *testing.T) {
	allocMachine().Run(t, 200)
}

// TestCanaryRecordAllocBudget proves that skipping the record length
// guard in logReader.next trips budget.Alloc.
func TestCanaryRecordAllocBudget(t *testing.T) {
	if os.Getenv(canaryEnv) == "skip-record-len-check" {
		defer walstore.SetBugForTest("skip-record-len-check")()
		allocMachine().Run(t, 200)
		return
	}
	out, err := runCanaryChild(t, "TestCanaryRecordAllocBudget", "skip-record-len-check")
	assertCanaryFailed(t, out, err, "budget:", "op sequence")
}
