package transferledger

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/tmc/fuzztape"
	"github.com/tmc/fuzztape/corpus"
	"github.com/tmc/fuzztape/model"
	"github.com/tmc/fuzztape/stats"
)

// ledgerModel uses a value array, independent of the ledger's mutable map.
type ledgerModel struct {
	balances     [maxAccounts]int
	count        int
	initialTotal int
}

type transfer struct {
	from, to, amount int
}

type createResult struct {
	id  int
	err error
}

func (m *ledgerModel) create(balance int) createResult {
	if balance < 0 || balance > maxBalance {
		return createResult{err: errBalance}
	}
	if m.count == maxAccounts {
		return createResult{err: errFull}
	}
	id := m.count
	m.balances[id] = balance
	m.count++
	m.initialTotal += balance
	return createResult{id: id}
}

func (m *ledgerModel) transfer(v transfer) error {
	switch {
	case v.amount < 0:
		return errAmount
	case v.from < 0 || v.from >= m.count:
		return errAccount
	case v.amount > m.balances[v.from]:
		return errFunds
	case v.to < 0 || v.to >= m.count:
		return errAccount
	case v.from != v.to && m.balances[v.to]+v.amount > maxBalance:
		return errCapacity
	}
	m.balances[v.from] -= v.amount
	m.balances[v.to] += v.amount
	return nil
}

type reading struct {
	balance int
	err     string
}

// snapshot includes missing IDs on either side of the valid range.
func snapshot(l *ledger) [maxAccounts + 2]reading {
	var out [maxAccounts + 2]reading
	for i := range out {
		balance, err := l.balance(i - 1)
		out[i].balance = balance
		if err != nil {
			out[i].err = err.Error()
		}
	}
	return out
}

func (m *ledgerModel) snapshot() [maxAccounts + 2]reading {
	var out [maxAccounts + 2]reading
	for i := range out {
		id := i - 1
		if id >= 0 && id < m.count {
			out[i].balance = m.balances[id]
		} else {
			out[i].err = errAccount.Error()
		}
	}
	return out
}

var (
	genBalance = fuzztape.IntRange(-1, maxBalance+1)
	genAccount = fuzztape.IntRange(-1, maxAccounts)
	genAmount  = fuzztape.IntRange(-1, maxBalance+1)
)

var genTransfer fuzztape.Gen[transfer] = func(t *fuzztape.Tape) transfer {
	return transfer{genAccount(t), genAccount(t), genAmount(t)}
}

func machine(buggy bool) fuzztape.Machine[model.Pair[*ledger, *ledgerModel]] {
	createOp := model.Op(
		"create",
		genBalance,
		func(l *ledger, balance int) createResult {
			id, err := l.create(balance)
			return createResult{id: id, err: err}
		},
		(*ledgerModel).create,
	)
	createOp.Weight = 1

	transferOp := model.Op(
		"transfer",
		genTransfer,
		func(l *ledger, v transfer) error {
			return l.transfer(v.from, v.to, v.amount)
		},
		(*ledgerModel).transfer,
	)
	transferOp.Weight = 4

	checkEqual := model.Equal(snapshot, (*ledgerModel).snapshot)

	return fuzztape.Machine[model.Pair[*ledger, *ledgerModel]]{
		Name:   "FuzzTransfers",
		MaxOps: 24,
		Init: model.Init(
			func(*fuzztape.T) *ledger { return &ledger{buggy: buggy} },
			func(*fuzztape.T) *ledgerModel { return new(ledgerModel) },
		),
		Ops: []fuzztape.Op[model.Pair[*ledger, *ledgerModel]]{
			createOp,
			transferOp,
		},
		Check: func(t *fuzztape.T, p model.Pair[*ledger, *ledgerModel]) {
			if len(p.SUT.accounts) != p.Model.count {
				t.Errorf("account count = %d, want %d", len(p.SUT.accounts), p.Model.count)
			}
			sum := 0
			for id, bal := range p.SUT.accounts {
				if id < 0 || id >= p.Model.count {
					t.Errorf("unexpected account id %d (count %d)", id, p.Model.count)
				}
				if bal < 0 || bal > maxBalance {
					t.Errorf("account %d balance %d out of bounds [0, %d]", id, bal, maxBalance)
				}
				sum += bal
			}
			if sum != p.Model.initialTotal {
				t.Errorf("balance conservation violated: total=%d, want %d", sum, p.Model.initialTotal)
			}
			checkEqual(t, p)
		},
	}
}

func TestTransfers(t *testing.T) {
	m := machine(false)
	ops, rep := stats.Wrap(m.Ops)
	m.Ops = ops
	m.Run(t, 200)
	rep.Log(t)
	if missing := rep.Missing(); len(missing) > 0 {
		t.Fatalf("unexercised ops: %v", missing)
	}
}

func FuzzTransfers(f *testing.F) { machine(false).Fuzz(f) }

func TestTransferCorpusAudit(t *testing.T) {
	dir := filepath.Join("testdata", "fuzz", "FuzzTransfers")
	if findings := corpus.Audit(t, machine(false), dir); len(findings) > 0 {
		for _, f := range findings {
			t.Errorf("corpus audit: %s", f)
		}
	}
}

func TestTransferReplay(t *testing.T) {
	for _, tt := range []struct {
		name         string
		wantTrace    []string
		wantBalances [maxAccounts]int
		wantCount    int
	}{
		{
			name:         "missing-destination",
			wantTrace:    []string{"create", "transfer"},
			wantBalances: [maxAccounts]int{1},
			wantCount:    1,
		},
		{
			name:         "capacity",
			wantTrace:    []string{"create", "create", "transfer"},
			wantBalances: [maxAccounts]int{9, 9},
			wantCount:    2,
		},
		{
			name:         "create-errors",
			wantTrace:    []string{"create", "create", "create", "create", "create", "create", "create"},
			wantBalances: [maxAccounts]int{0, 1, 2, 3},
			wantCount:    4,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			data, err := corpus.ReadFile(filepath.Join("testdata", "fuzz", "FuzzTransfers", tt.name))
			if err != nil {
				t.Fatal(err)
			}
			m := machine(false)
			init := m.Init
			var got model.Pair[*ledger, *ledgerModel]
			m.Init = func(t *fuzztape.T) model.Pair[*ledger, *ledgerModel] {
				got = init(t)
				return got
			}
			if !m.Replay(t, data) {
				return
			}
			if got.Model.count != tt.wantCount || got.Model.balances != tt.wantBalances {
				t.Fatalf("final model = (count=%d, balances=%v), want (count=%d, balances=%v)",
					got.Model.count, got.Model.balances, tt.wantCount, tt.wantBalances)
			}
			if trace := m.Trace(t, data); !reflect.DeepEqual(trace, tt.wantTrace) {
				t.Fatalf("trace = %v, want %v", trace, tt.wantTrace)
			}
		})
	}
}

// Only this test's child process selects the mutant. The fuzz target
// always uses the fixed implementation, regardless of the environment.
func TestTransferCanary(t *testing.T) {
	const (
		modeEnv = "TRANSFERLEDGER_CANARY"
		seedEnv = "TRANSFERLEDGER_CANARY_SEED_FILE"
	)
	switch os.Getenv(modeEnv) {
	case "replay":
		data, err := corpus.ReadFile(os.Getenv(seedEnv))
		if err != nil {
			t.Fatal(err)
		}
		machine(true).Replay(t, data)
		return
	case "discover":
		m := machine(true)
		m.Name = ""
		m.Run(t, 500)
		return
	case "":
	default:
		t.Fatalf("unknown canary mode %q", os.Getenv(modeEnv))
	}

	for _, tt := range []struct {
		name      string
		wantOps   string
		wantTotal string
	}{
		{
			name:      "missing-destination",
			wantOps:   "op sequence (2 ops):\ncreate\ntransfer",
			wantTotal: "balance conservation violated: total=0, want 1",
		},
		{
			name:      "capacity",
			wantOps:   "op sequence (3 ops):\ncreate\ncreate\ntransfer",
			wantTotal: "balance conservation violated: total=17, want 18",
		},
	} {
		t.Run("replay/"+tt.name, func(t *testing.T) {
			seedPath, err := filepath.Abs(filepath.Join("testdata", "fuzz", "FuzzTransfers", tt.name))
			if err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			out := runCanaryChild(t, dir, []string{"-test.run=^TestTransferCanary$", "-test.v"}, map[string]string{
				modeEnv: "replay",
				seedEnv: seedPath,
			})
			for _, want := range []string{
				tt.wantTotal,
				"state diverged:",
			} {
				if !strings.Contains(out, want) {
					t.Fatalf("replay canary output missing %q:\n%s", want, out)
				}
			}
			if !strings.Contains(normalizedLines(out), tt.wantOps) {
				t.Fatalf("replay canary output missing %q:\n%s", tt.wantOps, out)
			}
		})
	}

	t.Run("discover", func(t *testing.T) {
		dir := t.TempDir()
		out := runCanaryChild(t, dir, []string{
			"-test.run=^TestTransferCanary$",
			"-test.v",
			"-fuzztape.seed=1",
		}, map[string]string{
			modeEnv: "discover",
		})
		for _, want := range []string{
			"balance conservation violated:",
			"state diverged:",
			"fuzztape: shrunk failing input",
		} {
			if !strings.Contains(out, want) {
				t.Fatalf("discover canary output missing %q:\n%s", want, out)
			}
		}
		if !strings.Contains(normalizedLines(out), "op sequence (2 ops):\ncreate\ntransfer") {
			t.Fatalf("discover canary did not shrink to create/transfer:\n%s", out)
		}
		if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
			t.Fatalf("discover canary left stray files in temp dir: entries=%v err=%v", entries, err)
		}
	})
}

func runCanaryChild(t *testing.T, dir string, args []string, overrides map[string]string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], args...)
	cmd.Dir = dir
	cmd.Env = replaceEnv(os.Environ(), overrides)
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("canary timed out: %v\n%s", ctx.Err(), out)
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 {
		t.Fatalf("canary did not fail as a test: %v\n%s", err, out)
	}
	return string(out)
}

func replaceEnv(env []string, overrides map[string]string) []string {
	out := make([]string, 0, len(env)+len(overrides))
	for _, entry := range env {
		key, _, _ := strings.Cut(entry, "=")
		if _, drop := overrides[key]; !drop {
			out = append(out, entry)
		}
	}
	for k, v := range overrides {
		out = append(out, k+"="+v)
	}
	return out
}

func normalizedLines(s string) string {
	lines := strings.Split(s, "\n")
	for i := range lines {
		lines[i] = strings.TrimSpace(lines[i])
	}
	return strings.Join(lines, "\n")
}
