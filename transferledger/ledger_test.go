package transferledger

import "testing"

func TestTransfer(t *testing.T) {
	for _, tt := range []struct {
		name     string
		from, to int
		amount   int
		want     [2]int
		wantErr  error
	}{
		{"move", 0, 1, 2, [2]int{4, 9}, nil},
		{"zero", 0, 1, 0, [2]int{6, 7}, nil},
		{"self", 1, 1, 7, [2]int{6, 7}, nil},
		{"negative", 0, 1, -1, [2]int{6, 7}, errAmount},
		{"missing_source", -1, 1, 1, [2]int{6, 7}, errAccount},
		{"missing_destination", 0, 2, 1, [2]int{6, 7}, errAccount},
		{"missing_destination_zero", 0, 2, 0, [2]int{6, 7}, errAccount},
		{"funds", 0, 1, 7, [2]int{6, 7}, errFunds},
		{"self_funds", 0, 0, 7, [2]int{6, 7}, errFunds},
		{"capacity", 0, 1, 3, [2]int{6, 7}, errCapacity},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var l ledger
			for _, balance := range []int{6, 7} {
				if _, err := l.create(balance); err != nil {
					t.Fatal(err)
				}
			}
			if err := l.transfer(tt.from, tt.to, tt.amount); err != tt.wantErr {
				t.Fatalf("transfer error = %v, want %v", err, tt.wantErr)
			}
			for id, want := range tt.want {
				if got, err := l.balance(id); got != want || err != nil {
					t.Errorf("balance(%d) = (%d, %v), want (%d, nil)", id, got, err, want)
				}
			}
			if len(l.accounts) != 2 {
				t.Errorf("account count = %d, want 2", len(l.accounts))
			}
		})
	}
}

func TestCreate(t *testing.T) {
	var l ledger
	for _, balance := range []int{-1, maxBalance + 1} {
		if _, err := l.create(balance); err != errBalance {
			t.Fatalf("create(%d) error = %v, want %v", balance, err, errBalance)
		}
	}
	for id := range maxAccounts {
		got, err := l.create(id)
		if got != id || err != nil {
			t.Fatalf("create(%d) = (%d, %v), want (%d, nil)", id, got, err, id)
		}
	}
	before := snapshot(&l)
	if _, err := l.create(0); err != errFull {
		t.Fatalf("full create error = %v, want %v", err, errFull)
	}
	if after := snapshot(&l); after != before {
		t.Fatalf("full create changed balances: before=%v after=%v", before, after)
	}
	if got, err := l.balance(maxAccounts); got != 0 || err != errAccount {
		t.Fatalf("missing balance = (%d, %v), want (0, %v)", got, err, errAccount)
	}
}
