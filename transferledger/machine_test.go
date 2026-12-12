package transferledger

import (
	"fmt"
	"math/rand/v2"
	"strconv"
	"testing"

	"github.com/tmc/fuzztape"
	"github.com/tmc/fuzztape/model"
	"github.com/tmc/fuzztape/stats"
)

// ledgerModel tracks the specification state in a value array, independent of
// the ledger's mutable map and its internal error-checking order.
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

func (m *ledgerModel) canCreate(balance int) bool {
	return balance >= 0 && balance <= maxBalance && m.count < maxAccounts
}

func (m *ledgerModel) canTransfer(v transfer) bool {
	if v.amount < 0 || v.from < 0 || v.from >= m.count || v.to < 0 || v.to >= m.count {
		return false
	}
	if v.amount > m.balances[v.from] {
		return false
	}
	return v.from == v.to || m.balances[v.to]+v.amount <= maxBalance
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

// The saved tapes encode [-1, high] as a single offset from -1.
// IntRange across zero draws a separate sign starting in v0.5.
func ledgerInt(high int) fuzztape.Gen[int] {
	return func(t *fuzztape.Tape) int { return t.IntN(high+2) - 1 }
}

var (
	genBalance = ledgerInt(maxBalance + 1)
	genAccount = ledgerInt(maxAccounts)
	genAmount  = ledgerInt(maxBalance + 1)
)

var genTransfer fuzztape.Gen[transfer] = func(t *fuzztape.Tape) transfer {
	return transfer{genAccount(t), genAccount(t), genAmount(t)}
}

type pair = model.Pair[*ledger, *ledgerModel]

func machine(buggy bool) fuzztape.Machine[pair] {
	createOp := fuzztape.NewRecordedOp("create", genBalance, strconv.Itoa, func(t *fuzztape.T, p pair, balance int) {
		wantOK := p.Model.canCreate(balance)
		id, err := p.SUT.create(balance)
		if (err == nil) != wantOK {
			t.Fatalf("create(%d) err=%v, want accepted=%v", balance, err, wantOK)
		}
		if err == nil {
			if id != p.Model.count {
				t.Fatalf("create(%d) id=%d, want %d", balance, id, p.Model.count)
			}
			p.Model.balances[id] = balance
			p.Model.count++
			p.Model.initialTotal += balance
		}
	})
	createOp.Weight = 1

	transferOp := fuzztape.NewRecordedOp("transfer", genTransfer, transfer.String, func(t *fuzztape.T, p pair, v transfer) {
		wantOK := p.Model.canTransfer(v)
		err := p.SUT.transfer(v.from, v.to, v.amount)
		if (err == nil) != wantOK {
			t.Fatalf("transfer(%s) err=%v, want accepted=%v", v, err, wantOK)
		}
		if err == nil {
			p.Model.balances[v.from] -= v.amount
			p.Model.balances[v.to] += v.amount
		}
	})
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

func TestTransfers(t *testing.T) {
	m := machine(false)
	ops, rep := stats.Wrap(m.Ops)
	m.Ops = ops
	m.Run(t, 200)
	rep.Check(t)
}

func FuzzTransfers(f *testing.F) { machine(false).Fuzz(f) }

// TestTransferRejectf demonstrates T.Rejectf for a post-draw precondition
// (requiring two distinct live accounts) and observes the rejection rate
// via Machine.Exec so excessive filtering does not go unnoticed.
func TestTransferRejectf(t *testing.T) {
	m := fuzztape.Machine[*ledger]{
		MaxOps: 16,
		Init: func(*fuzztape.T) *ledger {
			l := &ledger{}
			for range 3 {
				_, _ = l.create(5)
			}
			return l
		},
		Ops: []fuzztape.Op[*ledger]{
			{
				Name: "transfer_distinct",
				Apply: func(t *fuzztape.T, l *ledger) {
					from := fuzztape.IntRange(0, 2)(t.Tape)
					to := fuzztape.IntRange(0, 2)(t.Tape)
					if from == to {
						t.Rejectf("self-transfer on account %d", from)
					}
					_ = l.transfer(from, to, fuzztape.IntRange(1, 3)(t.Tape))
				},
			},
		},
		Check: func(t *fuzztape.T, l *ledger) {
			sum := 0
			for _, bal := range l.accounts {
				sum += bal
			}
			if sum != 15 {
				t.Fatalf("total balance = %d, want 15", sum)
			}
		},
	}

	rng := rand.NewChaCha8([32]byte{1})
	var applied, rejected int
	for range 200 {
		buf := make([]byte, 64)
		rng.Read(buf)
		res := m.Exec(buf)
		if res.Failure != nil {
			t.Fatalf("unexpected failure: %v", res.Failure)
		}
		for _, rec := range res.Records {
			switch rec.Outcome {
			case fuzztape.Applied:
				applied++
			case fuzztape.Rejected:
				rejected++
			}
		}
	}
	total := applied + rejected
	t.Logf("transfer_distinct: applied=%d rejected=%d (%.1f%% rejected)", applied, rejected, 100*float64(rejected)/float64(total))
	if applied == 0 || rejected == 0 {
		t.Fatalf("expected both applied (%d) and rejected (%d) records", applied, rejected)
	}
	if rejected*2 > total {
		t.Errorf("rejection rate too high: %d/%d", rejected, total)
	}
}
