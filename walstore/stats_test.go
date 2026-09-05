package walstore_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/tmc/fuzztape/stats"
)

// TestStatsOpFrequency asserts that the store machine's ops all
// reach the store, and that the one op that can decline to apply —
// delete_live, which rejects a key that is not there — is not
// declining nearly all of the time.
//
// The reason to assert rather than just log is that a stateful test
// fails silently in one direction only. If the machine is wrong it
// says so; if the machine has quietly stopped reaching the code it
// claims to cover it says nothing at all, and every run is green. The
// vacuous fault machine this package used to have is the exact shape:
// its put op wrote a probe byte that consumed the armed fault before
// the store could hit one, so over 200 cases it swallowed 240 faults
// and the store returned an error 0 times. Nothing failed. A count of
// how often each op actually applied is what would have shown it, and
// it is the only thing that would have.
//
// The bound below is a floor on reach, not a target. It is loose
// enough that ordinary variation in how the tape draws keys will not
// trip it, and tight enough that an op which has stopped applying —
// a gate that always holds, a parameter generator that has drifted
// out of range — is caught rather than logged.
func TestStatsOpFrequency(t *testing.T) {
	wrapped, report := stats.Wrap(storeMachine.Ops)
	m := storeMachine
	m.Ops = wrapped
	m.Name = "" // count only the random cases, not the saved corpus

	m.Run(t, 2000)

	if missing := report.Missing(); len(missing) > 0 {
		t.Errorf("ops never applied in 2000 cases: %v", missing)
	}
	report.Log(t)

	// delete_live is the op that can reject, and it rejects most of
	// the time: about one draw in six applies, because a key drawn
	// from four is usually not among the ones currently live. That
	// is the price of settling applicability after the draw, and it
	// is worth knowing rather than assuming — the op still reaches
	// Delete some hundreds of times in this run, which is what
	// matters.
	//
	// The floor is one in ten, below the measured rate with enough
	// room that the ordinary variation between runs will not reach
	// it. An op that starts rejecting nine draws in ten is no longer
	// exercising the path it exists for, whatever the machine says
	// about its own correctness.
	applied, rejected := counts(t, report, "delete_live")
	if applied*10 < rejected {
		t.Errorf("delete_live applied %d, rejected %d: rejections dominate, the op barely reaches Delete", applied, rejected)
	}
}

// counts pulls one op's applied and rejected counts out of a report.
//
// Report offers Missing, Log, and String, and only String carries the
// numbers, so this parses them back out of it. A per-op accessor
// upstream would remove the need.
func counts(t *testing.T, r *stats.Report, name string) (applied, rejected int) {
	t.Helper()
	for _, f := range strings.Fields(r.String()) {
		got, nums, ok := strings.Cut(f, ":")
		if !ok || got != name {
			continue
		}
		a, rj, ok := strings.Cut(nums, "/")
		if !ok {
			break
		}
		applied, _ = strconv.Atoi(a)
		rejected, _ = strconv.Atoi(rj)
		return applied, rejected
	}
	t.Fatalf("no counts for op %q in %q", name, r.String())
	return 0, 0
}
