package main

import (
	"bytes"
	"flag"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/tmc/fuzztape"
)

var crashFile = flag.String("crash", "", "libFuzzer crash `file` for TestCrashFile to replay")

const commitMsg = "C machine committed a privileged write after revocation"

// canary is testdata/crash-canary: the planted bug's minimal tape, shared
// with ccoverexample.
var canary = []byte{0, 1, 0, 2, 0, 3, 0, 1, 0, 2}

// steps returns the input byte each record of r drew.
func steps(r fuzztape.Result) []string {
	var out []string
	for _, rec := range r.Records {
		out = append(out, rec.Args)
	}
	return out
}

func TestDecode(t *testing.T) {
	tests := []struct {
		name      string
		tape      []byte
		wantSteps []string
		wantPhase int
	}{
		{"empty", nil, nil, 0},
		{"open", []byte{0, 1}, []string{"1"}, 1},
		{"stage", []byte{0, 1, 0, 2, 0, 3}, []string{"1", "2", "3"}, 3},
		{"reset", []byte{0, 1, 0, 2, 0, 0}, []string{"1", "2", "0"}, 0},
		{"revoke", []byte{0, 1, 0, 2, 0, 3, 0, 1}, []string{"1", "2", "3", "1"}, 4},
		// Every selector byte means the one op; 0..3 take one byte.
		{"selectors 0-3", []byte{3, 1, 2, 2, 1, 3, 0, 1}, []string{"1", "2", "3", "1"}, 4},
		// A selector of 4 or more also reads a uint64, so its step byte
		// comes nine bytes later.
		{"wide selector", []byte{4, 9, 9, 9, 9, 9, 9, 9, 9, 1}, []string{"1"}, 1},
		// Reads past the end are zero: the trailing selector draws step 0.
		{"truncated", []byte{0, 1, 0}, []string{"1", "0"}, 0},
		{"max ops", bytes.Repeat([]byte{0, 1}, maxOps+1), slices.Repeat([]string{"1"}, maxOps), 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := fuzzMachine.Exec(tt.tape)
			if r.Failure != nil {
				t.Fatalf("Exec(%x) failed: %s", tt.tape, r.Failure.Message)
			}
			if got := steps(r); !slices.Equal(got, tt.wantSteps) {
				t.Errorf("Exec(%x) steps = %v, want %v", tt.tape, got, tt.wantSteps)
			}
			if got := new(cMachine).phase(); got != tt.wantPhase {
				t.Errorf("Exec(%x) phase = %d, want %d", tt.tape, got, tt.wantPhase)
			}
		})
	}
}

// TestModel checks the C transitions against refModel on tapes drawn
// from the transition bytes, which reach every phase. Machine.Run's
// uniform bytes almost never get past phase 1.
func TestModel(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	commits := 0
	for range 5000 {
		tape := make([]byte, 2*(1+rng.Intn(maxOps)))
		for i := range tape {
			tape[i] = byte(rng.Intn(4))
		}
		got, want := diffMachine.Exec(tape), fuzzMachine.Exec(tape)
		if f := got.Failure; f != nil && f.Message != commitMsg {
			t.Fatalf("Exec(%x): %s", tape, f.Message)
		}
		if !slices.Equal(got.Records, want.Records) || (got.Failure == nil) != (want.Failure == nil) {
			t.Fatalf("Exec(%x): diffMachine and fuzzMachine disagree:\n%+v\n%+v", tape, got, want)
		}
		if got.Failure != nil {
			commits++
		}
	}
	if commits == 0 {
		t.Fatal("no tape reached the revoked commit; the test is not exercising phase 4")
	}
}

func TestDiffMachine(t *testing.T) {
	diffMachine.Run(t, 500)
}

func TestCrashCanary(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "crash-canary"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, canary) {
		t.Fatalf("testdata/crash-canary = %x, want %x", data, canary)
	}
	if os.Getenv("COMBINED_CANARY") == "fixed" {
		checkFixed(t, data)
		return
	}

	t.Run("bug_enabled", func(t *testing.T) {
		for _, m := range []struct {
			name string
			exec func([]byte) fuzztape.Result
		}{
			{"fuzzMachine", fuzzMachine.Exec},
			{"diffMachine", diffMachine.Exec},
		} {
			name, r := m.name, m.exec(data)
			if got, want := steps(r), []string{"1", "2", "3", "1", "2"}; !slices.Equal(got, want) {
				t.Errorf("%s steps = %v, want %v", name, got, want)
			}
			f := r.Failure
			if f == nil || f.Phase != fuzztape.PhaseCheck || f.Op != 4 || f.Message != commitMsg {
				t.Errorf("%s failure = %+v, want Check after op 4: %s", name, f, commitMsg)
			}
		}
		if got := testOneInput(data); got != commitMsg {
			t.Errorf("LLVMFuzzerTestOneInput panic = %v, want %q", got, commitMsg)
		}
		// One step short of the bug must pass.
		if f := fuzzMachine.Exec(data[:8]).Failure; f != nil {
			t.Errorf("Exec(%x) failed: %s", data[:8], f.Message)
		}
	})

	t.Run("bug_disabled", func(t *testing.T) {
		if testing.Short() {
			t.Skip("rebuilds the C state machine")
		}
		bin := filepath.Join(t.TempDir(), "fixed.test")
		build := exec.Command("go", "test", "-c", "-o", bin, ".")
		build.Env = append(os.Environ(), "CGO_CFLAGS="+os.Getenv("CGO_CFLAGS")+" -DCOMBINED_DISABLE_REVOKED_COMMIT")
		if out, err := build.CombinedOutput(); err != nil {
			t.Fatalf("build with -DCOMBINED_DISABLE_REVOKED_COMMIT: %v\n%s", err, out)
		}
		cmd := exec.Command(bin, "-test.run=^TestCrashCanary$", "-test.v")
		cmd.Env = append(os.Environ(), "COMBINED_CANARY=fixed")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("canary failed with the bug disabled: %v\n%s", err, out)
		}
		if !bytes.Contains(out, []byte("checked fixed build")) {
			t.Fatalf("child did not run the fixed-build checks:\n%s", out)
		}
	})
}

// TestCrashFile replays a file libFuzzer wrote, such as build/crash-*,
// through fuzzMachine and logs the steps it decodes to:
//
//	go test -run TestCrashFile -crash build/crash-<hash>
//
// It fails if the file still reproduces the bug.
func TestCrashFile(t *testing.T) {
	if *crashFile == "" {
		t.Skip("no -crash file")
	}
	data, err := os.ReadFile(*crashFile)
	if err != nil {
		t.Fatal(err)
	}
	r := fuzzMachine.Exec(data)
	t.Logf("%x decodes to steps %v", data, steps(r))
	if f := r.Failure; f != nil {
		t.Fatalf("%s after op %d: %s", f.Phase, f.Op, f.Message)
	}
}

// checkFixed runs in a test binary built with the bug disabled: the
// canary must decode to the same steps, end in phase 4, and pass.
func checkFixed(t *testing.T, data []byte) {
	r := fuzzMachine.Exec(data)
	if r.Failure != nil {
		t.Fatalf("fixed build: Exec(canary) failed: %s", r.Failure.Message)
	}
	if got, want := steps(r), []string{"1", "2", "3", "1", "2"}; !slices.Equal(got, want) {
		t.Fatalf("fixed build: steps = %v, want %v", got, want)
	}
	if got := new(cMachine).phase(); got != 4 {
		t.Fatalf("fixed build: phase = %d, want 4", got)
	}
	if got := testOneInput(data); got != nil {
		t.Fatalf("fixed build: LLVMFuzzerTestOneInput panicked: %v", got)
	}
	t.Log("checked fixed build")
}

// testOneInput calls the libFuzzer entry point and returns what it
// panicked with, or nil.
func testOneInput(data []byte) (v any) {
	defer func() { v = recover() }()
	callTestOneInput(data)
	return nil
}

// Example decodes the crash canary: five steps, with the invariant
// failing after the fifth.
func Example() {
	r := fuzzMachine.Exec(canary)
	for _, rec := range r.Records {
		fmt.Printf("%s(%s)\n", rec.Name, rec.Args)
	}
	fmt.Printf("%s after op %d: %s\n", r.Failure.Phase, r.Failure.Op, r.Failure.Message)
	// Output:
	// step(1)
	// step(2)
	// step(3)
	// step(1)
	// step(2)
	// check after op 4: C machine committed a privileged write after revocation
}
