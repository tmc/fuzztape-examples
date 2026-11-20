package walstore_test

import (
	"encoding/binary"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/tmc/ftusageexample/walstore"
	"github.com/tmc/fuzztape"
	"github.com/tmc/fuzztape/budget"
	"github.com/tmc/fuzztape/corpus"
)

// A canary is a negative control: a bug planted back into the store,
// and a machine that must find it on its own. Each one proves that an
// oracle fires when the invariant it guards is broken, which a green
// run of the fixed store cannot show.
type canary struct {
	name  string // subtest name, and how the child finds it
	bug   string // name passed to walstore.SetBugForTest
	iters int    // random cases the child may try

	// run runs the machine organically in the child process, saving
	// the shrunk failing input under the given corpus name.
	run func(t *testing.T, name string, iters int)
	// exec replays one input in this process.
	exec func(data []byte) fuzztape.Result

	// phases are where the planted bug may surface. Which one a run
	// reports depends on its seed: losing a record shows up in Check,
	// a log that no longer opens in Apply.
	phases []fuzztape.Phase
	// shape is the sequence every shrunk input must contain, in order,
	// each element a "|"-separated set of op names. When last is set,
	// the final element must match the final op, the one that failed.
	shape []string
	last  bool
}

// canaryFor returns a canary planting bug under m. Its name is the
// machine's label and the bug, such as "store-skip-tail-truncate".
func canaryFor[S any](label, bug string, m fuzztape.Machine[S], iters int, phases []fuzztape.Phase, last bool, shape ...string) canary {
	return canary{
		name:  label + "-" + bug,
		bug:   bug,
		iters: iters,
		run: func(t *testing.T, name string, iters int) {
			m := m
			m.Name = name
			m.Run(t, iters)
		},
		exec:   m.Exec,
		phases: phases,
		shape:  shape,
		last:   last,
	}
}

const (
	canaryEnv    = "WALSTORE_CANARY"
	canaryCorpus = "canary" // corpus name the child saves its shrunk input under
	write        = "put|delete|delete_live"
)

var canaries = []canary{
	// Bug 1: Open does not cut a torn tail away, so a record appended
	// after a crash lands behind the remains and is lost on the open
	// after that.
	canaryFor("store", "skip-tail-truncate", storeMachine, 2000,
		[]fuzztape.Phase{fuzztape.Apply, fuzztape.Check}, true,
		"crash", write, "reopen|crash"),
	// A rollover that does not sync the segment it seals leaves an
	// older segment for a crash to tear: a hole, and an Open that fails.
	canaryFor("store", "skip-roll-sync", storeMachine, 2000,
		[]fuzztape.Phase{fuzztape.Apply}, true,
		write, write, "crash"),
	// Bug 2: a failed append's partial record is left in the log, and
	// the records written after it are unreachable on the next open.
	canaryFor("fault", "skip-short-repair", faultMachine(), 1000,
		[]fuzztape.Phase{fuzztape.Apply, fuzztape.Check}, true,
		"short_write", write, "reopen|crash"),
	// The record-length guard: without it, a header's declared length
	// is allocated before the checksum can reject it. budget.Alloc
	// reports in Cleanup, after the last op, so only the order of the
	// ops that matter is pinned.
	canaryFor("alloc", "skip-record-len-check", allocMachine(), 200,
		[]fuzztape.Phase{fuzztape.Cleanup}, false,
		"write_huge_header", "open"),
	// The TLA+ specification is an oracle in its own right, and finds
	// the same durability bugs logModel does.
	canaryFor("spec", "skip-tail-truncate", specMachine, 2000,
		[]fuzztape.Phase{fuzztape.Apply}, true,
		"crash", "put|delete", "reopen|crash"),
	canaryFor("spec", "skip-roll-sync", specMachine, 2000,
		[]fuzztape.Phase{fuzztape.Apply}, true,
		"put|delete", "put|delete", "crash"),
}

// TestCanary runs each canary's machine in a child process with the
// bug planted, then checks what the child found, in this process,
// through Machine.Exec rather than by reading the child's log:
//
//   - the child failed, and saved exactly one shrunk input, into its
//     own temporary directory and nowhere else;
//   - the input fails with the bug planted, in an expected phase, on
//     its last op;
//   - the input passes with the bug removed, so the failure is the
//     bug's and not the harness's;
//   - the op sequence has the shape the bug needs.
//
// The shrunk sequence itself varies with the child's random seed, so
// it is logged rather than pinned; TestCorpusAudit pins the committed
// seeds exactly.
func TestCanary(t *testing.T) {
	if name := os.Getenv(canaryEnv); name != "" {
		runCanaryChild(t, name)
		return
	}
	for _, c := range canaries {
		t.Run(c.name, func(t *testing.T) {
			data := runCanary(t, c)

			restore := walstore.SetBugForTest(c.bug)
			res := c.exec(data)
			restore()
			ops := opNames(res)
			t.Logf("shrunk to %d bytes, %d ops: %s", len(data), len(ops), strings.Join(ops, ", "))

			f := res.Failure
			switch {
			case f == nil:
				t.Fatalf("shrunk input passes with %s planted", c.bug)
			case !slices.Contains(c.phases, f.Phase):
				t.Errorf("failure phase = %s, want one of %v: %s", f.Phase, c.phases, f.Message)
			case f.Op != len(res.Records)-1:
				t.Errorf("failure at op %d of %d, want the last: %s", f.Op, len(res.Records), f.Message)
			}
			if !hasShape(ops, c.shape, c.last) {
				t.Errorf("shrunk sequence %v lacks the shape %v", ops, c.shape)
			}
			if f := c.exec(data).Failure; f != nil {
				t.Errorf("shrunk input fails without %s planted: %s: %s", c.bug, f.Phase, f.Message)
			}
		})
	}
}

// runCanaryChild is the child half of TestCanary: it plants the named
// canary's bug and runs its machine.
func runCanaryChild(t *testing.T, name string) {
	// The child saves a corpus file relative to its working directory.
	// In the package directory that would land beside the real corpus.
	if _, err := os.Stat("testdata/fuzz/FuzzStore"); err == nil {
		t.Fatalf("%s is set in the package directory; the canary child must run in a scratch directory", canaryEnv)
	}
	for _, c := range canaries {
		if c.name != name {
			continue
		}
		defer walstore.SetBugForTest(c.bug)()
		c.run(t, canaryCorpus, c.iters)
		return
	}
	t.Fatalf("no canary %q", name)
}

// runCanary runs c in a child process whose working directory is a
// fresh t.TempDir, and returns the shrunk input it saved there. It fails the test if the child passed or wrote
// anything other than that one corpus file.
func runCanary(t *testing.T, c canary) []byte {
	t.Helper()
	dir := t.TempDir()
	cmd := exec.Command(os.Args[0], "-test.run=^TestCanary$")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), canaryEnv+"="+c.name)
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("canary child passed with %s planted; output:\n%s", c.bug, out)
	}
	if _, ok := err.(*exec.ExitError); !ok {
		t.Fatalf("run canary child: %v", err)
	}

	var files []string
	err = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(dir, path)
			files = append(files, filepath.ToSlash(rel))
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || !strings.HasPrefix(files[0], "testdata/fuzz/"+canaryCorpus+"/") {
		t.Fatalf("canary child wrote %v, want one file under testdata/fuzz/%s; output:\n%s", files, canaryCorpus, out)
	}
	seeds, err := corpus.Seeds(filepath.Join(dir, "testdata", "fuzz", canaryCorpus))
	if err != nil {
		t.Fatal(err)
	}
	return seeds[0]
}

// hasShape reports whether ops contains shape as a subsequence, each
// element of shape a "|"-separated set of names. If last is set, the
// final element of shape must match the final op.
func hasShape(ops, shape []string, last bool) bool {
	matches := func(op, set string) bool { return slices.Contains(strings.Split(set, "|"), op) }
	if last {
		if len(ops) == 0 || !matches(ops[len(ops)-1], shape[len(shape)-1]) {
			return false
		}
		ops, shape = ops[:len(ops)-1], shape[:len(shape)-1]
	}
	i := 0
	for _, op := range ops {
		if i < len(shape) && matches(op, shape[i]) {
			i++
		}
	}
	return i == len(shape)
}

// opNames returns the names of the ops in a result, in order.
func opNames(r fuzztape.Result) []string {
	names := make([]string, len(r.Records))
	for i, rec := range r.Records {
		names[i] = rec.Name
	}
	return names
}

// allocMachine opens stores over small segments whose record headers
// declare huge key and value lengths, under budget.Alloc, to check
// that the decoder never allocates what an untrusted length asks for.
func allocMachine() fuzztape.Machine[*walstore.MemVolume] {
	return fuzztape.Machine[*walstore.MemVolume]{
		MaxOps: 12,
		Init: func(t *fuzztape.T) *walstore.MemVolume {
			// Leave room for bufio.NewReader (4 KiB per Open) and
			// -race overhead while still rejecting a 1 MiB allocation.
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
					kl := fuzztape.Pick(t.Tape, []uint64{1 << 20, 2 << 20})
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
