package boundedrecord

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/tmc/fuzztape"
	"github.com/tmc/fuzztape-examples/internal/canarytest"
	"github.com/tmc/fuzztape/corpus"
)

func calls(r fuzztape.Result) []string {
	var out []string
	for _, rec := range r.Records {
		if rec.Args == "" {
			out = append(out, rec.Name)
		} else {
			out = append(out, rec.Name+"("+rec.Args+")")
		}
	}
	return out
}

func execState(m fuzztape.Machine[*state], data []byte) (fuzztape.Result, *state) {
	init := m.Init
	var s *state
	m.Init = func(t *fuzztape.T) *state {
		s = init(t)
		return s
	}
	return m.Exec(data), s
}

func TestRecordCorpusAudit(t *testing.T) {
	dir := filepath.Join("testdata", "fuzz", "FuzzRecord")
	for _, f := range corpus.Audit(t, machine(false), dir) {
		t.Errorf("corpus audit: %s", f)
	}
}

func readSeed(t *testing.T, name string) []byte {
	t.Helper()
	data, err := corpus.ReadFile(filepath.Join("testdata", "fuzz", "FuzzRecord", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestRecordReplay(t *testing.T) {
	for _, tt := range []struct {
		name      string
		tape      []byte // nil means testdata/fuzz/FuzzRecord/name
		wantCalls []string
	}{
		{
			name:      "length-order",
			wantCalls: []string{"build(0, 0x00, 0x00)", "mutate(65535)", "decode(bytes)"},
		},
		{
			name:      "truncation",
			wantCalls: []string{"build(1, 0x78, 0x00)", "decode(bytes)", "truncate", "decode(one-byte)"},
		},
		{
			name:      "multi-record",
			wantCalls: []string{"build(1, 0x61, 0x01)", "append_record(1, 0x62, 0x02)", "decode(one-byte)"},
		},
		{
			name:      "boundary-255",
			tape:      []byte{0, 4, 255, 0, 0, 0, 0, 0, 0, 0, 0x55, 0x03, 2, 0},
			wantCalls: []string{"build(255, 0x55, 0x03)", "decode(bytes)"},
		},
		{
			name:      "boundary-256",
			tape:      []byte{0, 2, 0x55, 0x03, 2, 1},
			wantCalls: []string{"build(256, 0x55, 0x03)", "decode(one-byte)"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			data := tt.tape
			if data == nil {
				data = readSeed(t, tt.name)
			}
			r := machine(false).Exec(data)
			if r.Failure != nil {
				t.Fatalf("fixed decoder failed %q: %s", calls(r), r.Failure.Message)
			}
			if got := calls(r); !slices.Equal(got, tt.wantCalls) {
				t.Errorf("calls = %q, want %q", got, tt.wantCalls)
			}
		})
	}
}

func TestRecordAllocationControl(t *testing.T) {
	tape := []byte{0, 1, 'x', 1, 2, 0}
	if r := machine(true).Exec(tape); r.Failure != nil {
		t.Fatalf("benign mutant failed %q: %s", calls(r), r.Failure.Message)
	}
}

const canaryEnv = "BOUNDEDRECORD_ALLOCATION_CANARY"

func TestRecordAllocationCanary(t *testing.T) {
	if os.Getenv(canaryEnv) == "discover" {
		canarytest.GuardChildDir(t, canaryEnv, "FuzzRecord")
		machine(true).Run(t, 500)
		return
	}

	t.Run("replay", func(t *testing.T) {
		r := checkOverBudget(t, readSeed(t, "length-order"))
		if got, want := canarytest.OpNames(r), []string{"build", "mutate", "decode"}; !slices.Equal(got, want) {
			t.Errorf("ops = %q, want %q", got, want)
		}
	})

	t.Run("discover", func(t *testing.T) {
		data := canarytest.Discover(t, canaryEnv, "discover", "TestRecordAllocationCanary", "FuzzRecord", "-fuzztape.seed=1")
		r := checkOverBudget(t, data)
		t.Logf("shrunk to %d bytes: %q: %s", len(data), calls(r), r.Failure.Message)
	})
}

func checkOverBudget(t *testing.T, data []byte) fuzztape.Result {
	t.Helper()
	if r := machine(false).Exec(data); r.Failure != nil {
		t.Fatalf("fixed decoder failed %q: %s", calls(r), r.Failure.Message)
	}
	r, s := execState(machine(true), data)
	if r.Failure == nil {
		t.Fatalf("mutant passed: %q", calls(r))
	}
	if r.Failure.Phase != fuzztape.PhaseCleanup {
		t.Fatalf("failure in %s: %s; want budget.Alloc's end-of-sequence check", r.Failure.Phase, r.Failure.Message)
	}
	if !canarytest.HasShape(canarytest.OpNames(r), []string{"build", "mutate", "decode"}, false) {
		t.Errorf("ops = %q, want shape [build, mutate, decode]", canarytest.OpNames(r))
	}
	if !errors.Is(s.lastErr, errTooLarge) {
		t.Errorf("lastErr = %v, want %v", s.lastErr, errTooLarge)
	}
	return r
}

// Repeated reads of a valid frame must fit the same budget as other tapes.
// A fresh lookahead buffer per read used to exhaust it in the harness.
func TestRepeatedDataEOF(t *testing.T) {
	data := []byte{0, 2, 0, 0} // build a 256-byte payload
	for range 16 {
		data = append(data, 2, 3) // decode(data-err)
	}
	r := machine(false).Exec(data)
	if r.Failure != nil {
		t.Fatal(r.Failure.Message)
	}
	got := calls(r)
	if len(got) != 17 || got[0] != "build(256, 0x00, 0x00)" {
		t.Fatalf("unexpected sequence: %v", got)
	}
	for _, call := range got[1:] {
		if call != "decode(data-err)" {
			t.Fatalf("unexpected call: %s", call)
		}
	}
}
