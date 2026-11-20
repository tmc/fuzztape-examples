package main

import (
	"bytes"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestReplayNormal(t *testing.T) {
	replayTape([]byte{0, 1, 0, 2, 0, 3})
	if got := machinePhase(); got != 3 {
		t.Fatalf("phase after 1,2,3 = %d, want 3", got)
	}

	replayTape([]byte{0, 1, 0, 2, 0, 0})
	if got := machinePhase(); got != 0 {
		t.Fatalf("phase after 1,2,0 = %d, want 0", got)
	}

	if !combinedMachine.Replay(t, []byte{0, 1, 0, 2, 0, 3, 0, 1}) {
		t.Fatal("combinedMachine.Replay failed on valid sequence 1,2,3,1")
	}
	if got := machinePhase(); got != 4 {
		t.Fatalf("phase after 1,2,3,1 = %d, want 4", got)
	}
}

func TestMachine(t *testing.T) {
	combinedMachine.Run(t, 500)
}

// TestTapeParity verifies that replayTape (the libFuzzer path) and
// combinedMachine (the fuzztape.Machine / ccoverexample path) decode
// arbitrary byte slices identically, including selector bytes >= 4 that
// consume an extra uint64 in Tape.IntN.
func TestTapeParity(t *testing.T) {
	rng := rand.New(rand.NewSource(42))
	for i := range 200 {
		data := make([]byte, rng.Intn(64))
		rng.Read(data)

		if !combinedMachine.Replay(t, data) {
			t.Fatalf("case %d (%x): combinedMachine.Replay failed", i, data)
		}
		wantPhase := machinePhase()

		replayTape(data)
		if gotPhase := machinePhase(); gotPhase != wantPhase {
			t.Fatalf("case %d (%x): replayTape phase = %d, combinedMachine phase = %d", i, data, gotPhase, wantPhase)
		}
	}
}

func TestCrossEngineReplayCanary(t *testing.T) {
	canaryPath := filepath.Join("testdata", "crash-canary")
	data, err := os.ReadFile(canaryPath)
	if err != nil {
		t.Fatalf("reading canary crash file: %v", err)
	}
	wantCanary := []byte{0, 1, 0, 2, 0, 3, 0, 1, 0, 2}
	if !bytes.Equal(data, wantCanary) {
		t.Fatalf("%s = %x, want %x (ccoverexample-compatible tape)", canaryPath, data, wantCanary)
	}

	switch os.Getenv("COMBINED_CANARY") {
	case "libfuzzer":
		runLLVMFuzzerTestOneInput(data)
		return
	case "machine":
		combinedMachine.Replay(t, data)
		return
	case "fixed":
		runLLVMFuzzerTestOneInput(data)
		if got := machinePhase(); got != 4 {
			t.Fatalf("fixed libfuzzer phase = %d, want 4", got)
		}
		if !combinedMachine.Replay(t, data) {
			t.Fatal("fixed combinedMachine.Replay failed on canary")
		}
		if got := machinePhase(); got != 4 {
			t.Fatalf("fixed machine phase = %d, want 4", got)
		}
		return
	}

	for _, mode := range []string{"libfuzzer", "machine"} {
		t.Run("bug_enabled/"+mode, func(t *testing.T) {
			cmd := exec.Command(os.Args[0], "-test.run=^TestCrossEngineReplayCanary$")
			cmd.Env = append(os.Environ(), "COMBINED_CANARY="+mode)
			out, err := cmd.CombinedOutput()
			if err == nil {
				t.Fatalf("canary did not fail under %s with bug enabled; output:\n%s", mode, out)
			}
			if !strings.Contains(string(out), "committed a privileged write after revocation") {
				t.Fatalf("%s failed without the expected oracle message:\n%s", mode, out)
			}
		})
	}

	t.Run("bug_disabled", func(t *testing.T) {
		if testing.Short() {
			t.Skip("rebuilds the C state machine")
		}
		tmpDir := t.TempDir()
		bin := filepath.Join(tmpDir, "combined_fixed.test")
		build := exec.Command("go", "test", "-c", "-o", bin, ".")
		build.Env = append(os.Environ(), "CGO_CFLAGS="+os.Getenv("CGO_CFLAGS")+" -DCOMBINED_DISABLE_REVOKED_COMMIT")
		if out, err := build.CombinedOutput(); err != nil {
			t.Fatalf("building -DCOMBINED_DISABLE_REVOKED_COMMIT test binary: %v\n%s", err, out)
		}

		cmd := exec.Command(bin, "-test.run=^TestCrossEngineReplayCanary$")
		cmd.Env = append(os.Environ(), "COMBINED_CANARY=fixed")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("canary failed when bug was disabled with -DCOMBINED_DISABLE_REVOKED_COMMIT: %v\n%s", err, out)
		}
	})
}
