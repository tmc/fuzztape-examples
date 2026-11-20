package walstore_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/tmc/fuzztape"
	"github.com/tmc/fuzztape/stats"
)

// TestStatsOpFrequency asserts that storeMachine's ops all reach the
// store, that OpOver-based delete_live applies without rejections, and
// that the random cases genuinely exercise multi-segment rollover and
// non-empty crash cuts.
func TestStatsOpFrequency(t *testing.T) {
	var rollovers, nonEmptyCuts int

	ops := make([]fuzztape.Op[pair], len(storeMachine.Ops))
	copy(ops, storeMachine.Ops)
	for i := range ops {
		orig := ops[i].Apply
		switch ops[i].Name {
		case "put", "delete", "delete_live":
			ops[i].Apply = func(ft *fuzztape.T, p pair) {
				before := len(p.SUT.store.Segments())
				orig(ft, p)
				if len(p.SUT.store.Segments()) > before {
					rollovers++
				}
			}
		case "crash":
			ops[i].Apply = func(ft *fuzztape.T, p pair) {
				orig(ft, p)
				if p.SUT.lastCut > 0 {
					nonEmptyCuts++
				}
			}
		}
	}

	wrapped, report := stats.Wrap(ops)
	m := storeMachine
	m.Ops = wrapped
	m.Name = "" // count only the random cases, not the saved corpus

	m.Run(t, 2000)

	if missing := report.Missing(); len(missing) > 0 {
		t.Errorf("ops never applied in 2000 cases: %v", missing)
	}
	report.Log(t)

	applied, rejected := counts(t, report, "delete_live")
	if applied == 0 {
		t.Errorf("delete_live never applied in 2000 cases")
	}
	if rejected != 0 {
		t.Errorf("delete_live rejected %d times; OpOver should avoid rejections", rejected)
	}
	t.Logf("rollovers=%d non_empty_crash_cuts=%d", rollovers, nonEmptyCuts)
	if rollovers == 0 {
		t.Errorf("multi-segment rollover never occurred in 2000 cases")
	}
	if nonEmptyCuts == 0 {
		t.Errorf("non-empty crash truncation never occurred in 2000 cases")
	}
}

// TestStatsFaultMachine asserts that faultMachine exercises every op
// and that armed faults actually trigger non-zero store errors across
// write, read (including mid-record), sync, append, and truncate paths.
func TestStatsFaultMachine(t *testing.T) {
	var fc faultCounts
	m := faultMachineWithCounts(&fc)
	wrapped, report := stats.Wrap(m.Ops)
	m.Ops = wrapped
	m.Name = ""

	m.Run(t, 500)

	if missing := report.Missing(); len(missing) > 0 {
		t.Errorf("faultMachine ops never applied in 500 cases: %v", missing)
	}
	report.Log(t)
	t.Logf("fault errors: write=%d read=%d (mid=%d) sync=%d append=%d truncate=%d",
		fc.writeErrs, fc.readErrs, fc.midReadErrs, fc.syncErrs, fc.appendErrs, fc.truncateErrs)

	if fc.writeErrs == 0 {
		t.Errorf("faultMachine triggered 0 write errors")
	}
	if fc.readErrs == 0 || fc.midReadErrs == 0 {
		t.Errorf("faultMachine triggered read=%d midRead=%d errors, want both > 0", fc.readErrs, fc.midReadErrs)
	}
	if fc.syncErrs == 0 {
		t.Errorf("faultMachine triggered 0 sync errors")
	}
	if fc.appendErrs == 0 {
		t.Errorf("faultMachine triggered 0 append errors")
	}
	if fc.truncateErrs == 0 {
		t.Errorf("faultMachine triggered 0 truncate errors")
	}
}

// counts pulls one op's applied and rejected counts out of a report.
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
