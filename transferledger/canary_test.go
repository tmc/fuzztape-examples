package transferledger

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/tmc/fuzztape"
	"github.com/tmc/fuzztape-examples/internal/canarytest"
	"github.com/tmc/fuzztape/corpus"
)

// calls renders an execution's records as name(args) calls.
func calls(r fuzztape.Result) []string {
	var out []string
	for _, rec := range r.Records {
		out = append(out, rec.Name+"("+rec.Args+")")
	}
	return out
}

func TestTransferCorpusAudit(t *testing.T) {
	dir := filepath.Join("testdata", "fuzz", "FuzzTransfers")
	for _, f := range corpus.Audit(t, machine(false), dir) {
		t.Errorf("corpus audit: %s", f)
	}
}

func readSeed(t *testing.T, name string) []byte {
	t.Helper()
	data, err := corpus.ReadFile(filepath.Join("testdata", "fuzz", "FuzzTransfers", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// TestTransferReplay pins what each committed seed means: its calls with
// their arguments, and the model state the fixed ledger ends in.
func TestTransferReplay(t *testing.T) {
	for _, tt := range []struct {
		name         string
		wantCalls    []string
		wantBalances [maxAccounts]int
		wantCount    int
	}{
		{
			name:         "missing-destination",
			wantCalls:    []string{"create(1)", "transfer(0, 4, 1)"},
			wantBalances: [maxAccounts]int{1},
			wantCount:    1,
		},
		{
			name:         "capacity",
			wantCalls:    []string{"create(9)", "create(9)", "transfer(0, 1, 1)"},
			wantBalances: [maxAccounts]int{9, 9},
			wantCount:    2,
		},
		{
			name: "create-errors",
			wantCalls: []string{
				"create(-1)", "create(10)",
				"create(0)", "create(1)", "create(2)", "create(3)",
				"create(0)",
			},
			wantBalances: [maxAccounts]int{0, 1, 2, 3},
			wantCount:    4,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m := machine(false)
			init := m.Init
			var got pair
			m.Init = func(t *fuzztape.T) pair {
				got = init(t)
				return got
			}
			r := m.Exec(readSeed(t, tt.name))
			if r.Failure != nil {
				t.Fatalf("fixed ledger failed %q: %s", calls(r), r.Failure.Message)
			}
			if c := calls(r); !slices.Equal(c, tt.wantCalls) {
				t.Errorf("calls = %q, want %q", c, tt.wantCalls)
			}
			if got.Model.count != tt.wantCount || got.Model.balances != tt.wantBalances {
				t.Errorf("final model = (count=%d, balances=%v), want (count=%d, balances=%v)",
					got.Model.count, got.Model.balances, tt.wantCount, tt.wantBalances)
			}
		})
	}
}

const canaryEnv = "TRANSFERLEDGER_CANARY"

// TestTransferCanary checks that the machine catches the planted bug: the
// committed seeds fail against the mutant, and a Machine.Run child discovers
// and shrinks it from random inputs.
func TestTransferCanary(t *testing.T) {
	if os.Getenv(canaryEnv) == "discover" {
		canarytest.GuardChildDir(t, canaryEnv, "FuzzTransfers")
		machine(true).Run(t, 500)
		return
	}

	for _, tt := range []struct {
		name    string
		wantMsg string
	}{
		{"missing-destination", "balance conservation violated: total=0, want 1"},
		{"capacity", "balance conservation violated: total=17, want 18"},
	} {
		t.Run("replay/"+tt.name, func(t *testing.T) {
			r := checkConservationFailure(t, readSeed(t, tt.name))
			if r.Failure.Message != tt.wantMsg {
				t.Errorf("failure = %q, want %q", r.Failure.Message, tt.wantMsg)
			}
		})
	}

	t.Run("discover", func(t *testing.T) {
		data := canarytest.Discover(t, canaryEnv, "discover", "TestTransferCanary", "FuzzTransfers", "-fuzztape.seed=1")
		r := checkConservationFailure(t, data)
		t.Logf("shrunk to %d bytes: %q: %s", len(data), calls(r), r.Failure.Message)
		if !canarytest.HasShape(canarytest.OpNames(r), []string{"create", "transfer"}, true) {
			t.Errorf("shrunk ops %v lack shape [create, transfer]", canarytest.OpNames(r))
		}
	})
}

func checkConservationFailure(t *testing.T, data []byte) fuzztape.Result {
	t.Helper()
	r := canarytest.CheckDual(t, machine(false), machine(true), data, fuzztape.PhaseCheck)
	last := len(r.Records) - 1
	if r.Failure.Op != last || r.Records[last].Name != "transfer" {
		t.Fatalf("failure after op %d of %q, want check after the final transfer", r.Failure.Op, calls(r))
	}
	if !strings.HasPrefix(r.Failure.Message, "balance conservation violated:") {
		t.Fatalf("failure = %q, want balance conservation violation", r.Failure.Message)
	}
	return r
}
