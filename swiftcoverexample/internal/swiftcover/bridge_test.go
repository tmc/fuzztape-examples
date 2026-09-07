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
	if n := GuardCount(); n == 0 || n > Buckets {
		t.Fatalf("guard count = %d, want 1..%d", n, Buckets)
	}
	t.Logf("Swift guards: %d", GuardCount())
	Reset()
	if got := Snapshot(); got != [Buckets]byte{} {
		t.Fatal("reset left nonzero counters")
	}
	var previous [Buckets]byte
	for i, input := range [][]byte{{9, 9, 9, 9}, {0x81, 9, 9, 9}, {0x81, 0xa6, 9, 9}, {0x81, 0xa6, 0x50, 9}, {0x81, 0xa6, 0x50, 0xc3}} {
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
				if n != 0 && previous[j] == 0 {
					newEdge = true
				}
			}
			if !newEdge {
				t.Fatalf("phase %d added no Swift edge", i)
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
		previous = got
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
