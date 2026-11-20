//go:build darwin

package swiftcover

import (
	"fmt"
	"testing"
)

func Example() {
	Reset()
	Step(0x81)
	counters := Snapshot()
	fmt.Println(Phase(), len(counters), GuardCount() > 0)
	// Output: 1 256 true
}

func TestCoverage(t *testing.T) {
	SetBug(false)
	if n := GuardCount(); n == 0 || n > Buckets {
		t.Fatalf("guard count = %d, want 1..%d", n, Buckets)
	}
	t.Logf("Swift guards: %d", GuardCount())
	Reset()
	if got := Snapshot(); got != [Buckets]byte{} {
		t.Fatal("reset left nonzero counters")
	}
	var seen [Buckets]byte
	inputs := [][]byte{
		{9, 9, 9, 9},
		{0x81, 9, 9, 9},
		{0x81, 0xa6, 9, 9},
		{0x81, 0xa6, 0x50, 9},
		{0x81, 0xa6, 0x50, 0xc3},
	}
	for i, input := range inputs {
		Reset()
		for _, b := range input {
			Step(b)
		}
		got := Snapshot() // Take coverage before the instrumented observer runs.
		if got == [Buckets]byte{} {
			t.Fatal("Swift execution produced no coverage")
		}
		if i > 0 {
			newEdge := false
			for j, n := range got {
				if n != 0 && seen[j] == 0 {
					newEdge = true
				}
			}
			if !newEdge {
				t.Fatalf("phase %d added no previously unseen Swift edge", i)
			}
		}
		if phase := Phase(); phase != i {
			t.Fatalf("phase = %d, want %d", phase, i)
		}
		Reset()
		for _, b := range input {
			Step(b)
		}
		if Snapshot() != got {
			t.Fatal("replay counters differ")
		}
		for j, n := range got {
			if n != 0 {
				seen[j] = 1
			}
		}
	}

	// Verify input 0x00 resets Swift state to phase 0 and exercises its own edge.
	Reset()
	for _, b := range []byte{0x81, 0xa6, 0x00} {
		Step(b)
	}
	got := Snapshot()
	newEdge := false
	for j, n := range got {
		if n != 0 && seen[j] == 0 {
			newEdge = true
		}
	}
	if !newEdge {
		t.Fatal("input 0x00 reset added no previously unseen Swift edge")
	}
	if phase := Phase(); phase != 0 {
		t.Fatalf("phase after 0x00 reset = %d, want 0", phase)
	}
}

func TestSetBug(t *testing.T) {
	t.Cleanup(func() { SetBug(false) })
	SetBug(true)
	Reset()
	for _, b := range []byte{0x81, 0xa6, 0x50, 0xc3} {
		Step(b)
	}
	if got := Phase(); got != 0 {
		t.Fatalf("phase with bug enabled = %d, want 0", got)
	}
	SetBug(false)
	Reset()
	for _, b := range []byte{0x81, 0xa6, 0x50, 0xc3} {
		Step(b)
	}
	if got := Phase(); got != 4 {
		t.Fatalf("phase with bug disabled = %d, want 4", got)
	}
}

func ExampleReset() {
	Reset()
	fmt.Println(Snapshot() == [Buckets]byte{})
	// Output: true
}

func ExampleStep() {
	Reset()
	Step(0x81)
	fmt.Println(Phase())
	// Output: 1
}

func ExamplePhase() {
	Reset()
	fmt.Println(Phase())
	// Output: 0
}

func ExampleSetBug() {
	SetBug(true)
	defer SetBug(false)
	Reset()
	for _, b := range []byte{0x81, 0xa6, 0x50, 0xc3} {
		Step(b)
	}
	fmt.Println(Phase())
	// Output: 0
}

func ExampleSnapshot() {
	Reset()
	Step(0x81)
	fmt.Println(Snapshot() != [Buckets]byte{})
	// Output: true
}

func ExampleGuardCount() {
	fmt.Println(GuardCount() > 0)
	// Output: true
}

func ExampleWriteProfile() {
	// The default edge build has no source-profile runtime.
	fmt.Println(WriteProfile())
	// Output: write Swift profile: status -1
}
