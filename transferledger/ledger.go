package transferledger

import "errors"

const (
	maxAccounts = 4
	maxBalance  = 9
)

var (
	errBalance  = errors.New("invalid initial balance")
	errFull     = errors.New("ledger full")
	errAmount   = errors.New("negative amount")
	errAccount  = errors.New("account not found")
	errFunds    = errors.New("insufficient funds")
	errCapacity = errors.New("insufficient capacity")
)

// A ledger holds at most four accounts with balances from zero to nine.
// Its zero value is an empty, usable ledger. buggy enables the planted bug.
type ledger struct {
	accounts map[int]int
	buggy    bool
}

// create allocates the next account ID, starting at zero.
func (l *ledger) create(balance int) (int, error) {
	if balance < 0 || balance > maxBalance {
		return 0, errBalance
	}
	if len(l.accounts) == maxAccounts {
		return 0, errFull
	}
	if l.accounts == nil {
		l.accounts = make(map[int]int)
	}
	id := len(l.accounts)
	l.accounts[id] = balance
	return id, nil
}

func (l *ledger) balance(id int) (int, error) {
	balance, ok := l.accounts[id]
	if !ok {
		return 0, errAccount
	}
	return balance, nil
}

// transfer moves amount from one existing account to another. A zero
// amount or a self-transfer succeeds if the accounts and funds are valid.
func (l *ledger) transfer(from, to, amount int) error {
	if amount < 0 {
		return errAmount
	}
	source, ok := l.accounts[from]
	if !ok {
		return errAccount
	}
	if source < amount {
		return errFunds
	}
	if from == to {
		return nil
	}
	if l.buggy {
		// Planted bug: either destination check below can now reject
		// the transfer after the source has already lost money.
		l.accounts[from] = source - amount
	}
	destination, ok := l.accounts[to]
	if !ok {
		return errAccount
	}
	if amount > maxBalance-destination {
		return errCapacity
	}
	// The fixed path validates both accounts before changing either.
	l.accounts[from] = source - amount
	l.accounts[to] = destination + amount
	return nil
}
