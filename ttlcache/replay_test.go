//go:build fuzztape_preview

package ttlcache

import (
	"strings"
	"testing"

	"github.com/tmc/fuzztape"
	"github.com/tmc/fuzztape-examples/internal/canarytest"
)

// TestShrinkRefresh turns the long regression into a replay command for
// the fixed cache. Keep only failures caused by a premature eviction.
func TestShrinkRefresh(t *testing.T) {
	buggy := machine(true)
	data := refreshTape(t)
	early := func(r fuzztape.Result) bool {
		return r.Failure != nil && r.Failure.Phase == fuzztape.PhaseCheck &&
			strings.HasPrefix(r.Failure.Message, "cache mismatch after advance(")
	}
	short := buggy.Shrink(data, early)
	if len(short) >= len(data) {
		t.Fatalf("input did not shrink: %d bytes", len(short))
	}
	r := canarytest.CheckDual(t, machine(false), buggy, short, fuzztape.PhaseCheck)
	if !early(r) {
		t.Fatalf("unexpected failure: %s", r.Failure.Message)
	}
	t.Logf("%d → %d bytes: %s", len(data), len(short), strings.Join(calls(r.Records), ", "))
	t.Logf("-fuzztape.replay=%s", buggy.EncodeReplayToken("TestReplayRefresh", short))
}

// TestReplayRefresh runs just the supplied tape when given a replay token.
func TestReplayRefresh(t *testing.T) {
	machine(false).Run(t, 100)
}
