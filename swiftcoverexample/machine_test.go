package swiftcoverexample

import (
	"testing"

	"github.com/tmc/ftusageexample/swiftcoverexample/internal/swiftcover"
	"github.com/tmc/fuzztape"
)

var machine = fuzztape.Machine[struct{}]{
	Init: func(t *fuzztape.T) struct{} {
		swiftcover.Reset()
		return struct{}{}
	},
	Ops: []fuzztape.Op[struct{}]{
		{Name: "step", Apply: func(t *fuzztape.T, _ struct{}) {
			swiftcover.Step(t.Byte())
		}},
	},
	MaxOps: 8,
}

// The Go harness never observes phase: branch feedback must come from Swift.
func FuzzMachine(f *testing.F) {
	f.Add([]byte{0, 0x81})
	machine.Fuzz(f)
}

func TestReplay(t *testing.T) {
	machine.Replay(t, []byte{0, 0x81, 0, 0xa6, 0, 0x50, 0, 0xc3})
	if got := swiftcover.Phase(); got != 4 {
		t.Fatalf("phase = %d, want 4", got)
	}
}
