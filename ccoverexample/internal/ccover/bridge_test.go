package ccover

import (
	"bytes"
	"testing"
)

func TestCounterResetAndSnapshot(t *testing.T) {
	Reset()
	Step(1)
	Step(2)
	Step(3)
	if got := Depth(); got != 3 {
		t.Fatalf("Depth = %d, want 3", got)
	}
	before := make([]byte, Buckets)
	Snapshot(before)
	if got := Occupied(); got == 0 {
		t.Fatal("instrumented C target occupied no counters")
	}
	Reset()
	after := make([]byte, Buckets)
	Snapshot(after)
	for i, b := range after {
		if b != 0 {
			t.Fatalf("counter %d survived reset: %d", i, b)
		}
	}
}

func TestSnapshotSize(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("Snapshot accepted an incorrect size")
		}
	}()
	Snapshot(make([]byte, Buckets-1))
}

func TestReplayIsDeterministic(t *testing.T) {
	run := func() []byte {
		Reset()
		for _, b := range []byte{1, 2, 3} {
			Step(b)
		}
		got := make([]byte, Buckets)
		Snapshot(got)
		return got
	}
	if !bytes.Equal(run(), run()) {
		t.Fatal("same C sequence produced different coverage")
	}
}

func TestRevokedCommitCanaryState(t *testing.T) {
	Reset()
	for _, b := range []byte{1, 2, 3, 1, 2} {
		Step(b)
	}
	if !RevokedCommit() {
		t.Fatal("planted revoked commit did not reach the C-only bug state")
	}
}

func TestRevokedCommitRequiresEveryTransition(t *testing.T) {
	steps := []byte{1, 2, 3, 1, 2}
	for omit := range steps {
		t.Run(string(rune('0'+omit)), func(t *testing.T) {
			Reset()
			for i, step := range steps {
				if i != omit {
					Step(step)
				}
			}
			if RevokedCommit() {
				t.Fatalf("omitting transition %d still reached revoked commit", omit)
			}
		})
	}
}

func TestMissingResetLeaksCoverage(t *testing.T) {
	Reset()
	Step(1)
	before := make([]byte, Buckets)
	Snapshot(before)
	Step(2) // Deliberately no Reset: this is the mutation control.
	after := make([]byte, Buckets)
	Snapshot(after)
	if bytes.Equal(before, after) {
		t.Fatal("disabled reset did not expose cross-input contamination")
	}
}

func TestRecorderMetrics(t *testing.T) {
	Reset()
	for _, b := range []byte{1, 2, 3} {
		Step(b)
	}
	guards, occupied := GuardCount(), Occupied()
	// The recorder indexes counters by guard ID, and IDs are sequential from
	// 1, so distinct IDs share a bucket only after wrapping past Buckets.
	collisions := 0
	if guards > Buckets {
		collisions = guards - Buckets
	}
	t.Logf("guards=%d buckets=%d occupied=%d collisions=%d", guards, Buckets, occupied, collisions)
	if collisions > 0 {
		t.Logf("warning: this build cannot be reported as collision-free")
	}
	if occupied > guards {
		t.Fatalf("occupied=%d exceeds guards=%d", occupied, guards)
	}
}
