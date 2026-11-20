package transferledger

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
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

func (v transfer) String() string {
	return fmt.Sprintf("%d, %d, %d", v.from, v.to, v.amount)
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

type pair = model.Pair[*ledger, *ledgerModel]

// recordedOp is model.Op with the drawn argument recorded, so that
// Machine.Exec reports transfer(0, 1, 1) rather than a bare transfer.
// model.Op draws its argument internally and cannot record it.
func recordedOp[A any, R comparable](name string, g fuzztape.Gen[A], render func(A) string, sut func(*ledger, A) R, ref func(*ledgerModel, A) R) fuzztape.Op[pair] {
	return fuzztape.NewRecordedOp(name, g, render, func(t *fuzztape.T, p pair, v A) {
		if got, want := sut(p.SUT, v), ref(p.Model, v); got != want {
			t.Fatalf("%s(%s) = %v, model returned %v", name, render(v), got, want)
		}
	})
}

func machine(buggy bool) fuzztape.Machine[pair] {
	createOp := recordedOp(
		"create",
		genBalance,
		strconv.Itoa,
		func(l *ledger, balance int) createResult {
			id, err := l.create(balance)
			return createResult{id: id, err: err}
		},
		(*ledgerModel).create,
	)
	createOp.Weight = 1

	transferOp := recordedOp(
		"transfer",
		genTransfer,
		transfer.String,
		func(l *ledger, v transfer) error { return l.transfer(v.from, v.to, v.amount) },
		(*ledgerModel).transfer,
	)
	transferOp.Weight = 4

	checkEqual := model.Equal(snapshot, (*ledgerModel).snapshot)

	return fuzztape.Machine[pair]{
		Name:   "FuzzTransfers",
		MaxOps: 24,
		Init: model.Init(
			func(*fuzztape.T) *ledger { return &ledger{buggy: buggy} },
			func(*fuzztape.T) *ledgerModel { return new(ledgerModel) },
		),
		Ops: []fuzztape.Op[pair]{createOp, transferOp},
		Check: func(t *fuzztape.T, p pair) {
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

// calls renders an execution's records as name(args) calls.
func calls(r fuzztape.Result) []string {
	var out []string
	for _, rec := range r.Records {
		out = append(out, rec.Name+"("+rec.Args+")")
	}
	return out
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
// committed seeds fail against the mutant, and a pinned Machine.Run finds
// and shrinks it from random inputs. Only the child process started by
// the discover subtest runs the mutant under Run; the fuzz target always
// uses the fixed ledger.
func TestTransferCanary(t *testing.T) {
	if os.Getenv(canaryEnv) == "discover" {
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
		dir := t.TempDir()
		runCanaryChild(t, dir, "-test.run=^TestTransferCanary$", "-fuzztape.seed=1")

		// Run saves the shrunk input under the child's working
		// directory, and nothing else may appear there.
		var files []string
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				files = append(files, path)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(files) != 1 || filepath.Dir(files[0]) != filepath.Join(dir, "testdata", "fuzz", "FuzzTransfers") {
			t.Fatalf("discover canary wrote %q, want one seed in testdata/fuzz/FuzzTransfers", files)
		}
		data, err := corpus.ReadFile(files[0])
		if err != nil {
			t.Fatal(err)
		}

		r := checkConservationFailure(t, data)
		t.Logf("shrunk to %d bytes: %q: %s", len(data), calls(r), r.Failure.Message)
		var names []string
		for _, rec := range r.Records {
			names = append(names, rec.Name)
		}
		if want := []string{"create", "transfer"}; !slices.Equal(names, want) {
			t.Errorf("shrunk ops = %q, want %q", names, want)
		}
	})
}

// checkConservationFailure checks that data fails the mutant the way the
// planted bug fails, with the Check after the final transfer seeing money
// disappear, and that the fixed ledger passes it. It returns the mutant's
// result.
func checkConservationFailure(t *testing.T, data []byte) fuzztape.Result {
	t.Helper()
	if r := machine(false).Exec(data); r.Failure != nil {
		t.Fatalf("fixed ledger failed %q: %s", calls(r), r.Failure.Message)
	}
	r := machine(true).Exec(data)
	f := r.Failure
	if f == nil {
		t.Fatalf("mutant passed: %q", calls(r))
	}
	last := len(r.Records) - 1
	if f.Phase != fuzztape.Check || f.Op != last || r.Records[last].Name != "transfer" {
		t.Fatalf("failure in %s after op %d of %q, want check after the final transfer", f.Phase, f.Op, calls(r))
	}
	if !strings.HasPrefix(f.Message, "balance conservation violated:") {
		t.Fatalf("failure = %q, want balance conservation violation", f.Message)
	}
	return r
}

// runCanaryChild reruns this test binary in dir with canaryEnv set to
// discover and requires that it fail as a test.
func runCanaryChild(t *testing.T, dir string, args ...string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), canaryEnv+"=discover")
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("canary timed out: %v\n%s", ctx.Err(), out)
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 {
		t.Fatalf("canary: got %v, want test failure exit 1\n%s", err, out)
	}
}
