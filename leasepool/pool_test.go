package leasepool

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/tmc/fuzztape"
	"github.com/tmc/fuzztape/budget"
)

func resourceName(id int) string {
	return fmt.Sprintf("resource/%d", id)
}

func newTrackedPool(ledger *budget.Ledger) *pool {
	return newPool(
		func(id int) { ledger.Acquire(resourceName(id)) },
		func(id int) { ledger.Release(resourceName(id)) },
	)
}

func TestOpen(t *testing.T) {
	acquireErr := errors.New("acquisition failed")
	initErr := errors.New("initialization failed")
	for _, tt := range []struct {
		name       string
		callbacks  bool
		acquireErr error
		initErr    error
		wantErr    error
		wantCalls  [2]int
		wantPeak   int
	}{
		{name: "nil callbacks", wantPeak: 1},
		{name: "callbacks", callbacks: true, wantCalls: [2]int{1, 1}, wantPeak: 1},
		{name: "acquisition error", callbacks: true, acquireErr: acquireErr, wantErr: acquireErr, wantCalls: [2]int{1, 0}},
		{name: "initialization error", callbacks: true, initErr: initErr, wantErr: initErr, wantCalls: [2]int{1, 1}, wantPeak: 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var ledger budget.Ledger
			p := newTrackedPool(&ledger)
			var calls [2]int
			var acquire func() error
			var initialize func(int) error
			if tt.callbacks {
				acquire = func() error {
					calls[0]++
					return tt.acquireErr
				}
				initialize = func(id int) error {
					calls[1]++
					if id != 0 {
						t.Errorf("initialize id = %d, want 0", id)
					}
					if got := ledger.Outstanding(resourceName(id)); got != 1 {
						t.Errorf("outstanding during initialize = %d, want 1", got)
					}
					return tt.initErr
				}
			}
			l, err := p.open(acquire, initialize)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("open error = %v, want %v", err, tt.wantErr)
			}
			if calls != tt.wantCalls {
				t.Errorf("callback calls = %v, want %v", calls, tt.wantCalls)
			}
			if got := ledger.Peak(resourceName(0)); got != tt.wantPeak {
				t.Errorf("peak = %d, want %d", got, tt.wantPeak)
			}
			if tt.wantErr != nil {
				if l != nil {
					t.Fatalf("failed open returned lease %+v", l)
				}
				if err == tt.wantErr {
					t.Errorf("open returned unwrapped error %v", err)
				}
				if got := p.live(); len(got) != 0 {
					t.Errorf("live after failed open = %v, want empty", got)
				}
				if got := ledger.Outstanding(resourceName(0)); got != 0 {
					t.Errorf("outstanding after failed open = %d, want 0", got)
				}
				l, err = p.open(nil, nil)
				if err != nil {
					t.Fatalf("open after error: %v", err)
				}
			}
			if l == nil || l.id != 0 {
				t.Fatalf("lease = %+v, want id 0", l)
			}
			if got := p.live(); !slices.Equal(got, []int{0}) {
				t.Errorf("live = %v, want [0]", got)
			}
			if err := l.close(); err != nil {
				t.Fatalf("close: %v", err)
			}
			if got := ledger.Outstanding(resourceName(0)); got != 0 {
				t.Errorf("outstanding after close = %d, want 0", got)
			}
		})
	}
}

func TestPoolCapacityAndReuse(t *testing.T) {
	var ledger budget.Ledger
	p := newTrackedPool(&ledger)
	var leases []*lease
	for id := range poolSize {
		l, err := p.open(nil, nil)
		if err != nil {
			t.Fatalf("open resource %d: %v", id, err)
		}
		if l.id != id {
			t.Fatalf("lease id = %d, want %d", l.id, id)
		}
		leases = append(leases, l)
	}
	l, err := p.open(func() error {
		t.Error("exhausted pool called acquire")
		return nil
	}, func(int) error {
		t.Error("exhausted pool called initialize")
		return nil
	})
	if l != nil || !errors.Is(err, errExhausted) {
		t.Fatalf("open exhausted pool = (%v, %v), want (nil, %v)", l, err, errExhausted)
	}
	if err := leases[1].close(); err != nil {
		t.Fatal(err)
	}
	if got := p.live(); !slices.Equal(got, []int{0, 2}) {
		t.Errorf("live after close = %v, want [0 2]", got)
	}
	l, err = p.open(nil, nil)
	if err != nil {
		t.Fatalf("open returned resource: %v", err)
	}
	if l.id != 1 {
		t.Errorf("reused id = %d, want 1", l.id)
	}
	leases = append(leases, l)
	snapshot := p.live()
	if !slices.Equal(snapshot, []int{0, 1, 2}) {
		t.Fatalf("live = %v, want [0 1 2]", snapshot)
	}
	snapshot[0] = -1
	if got := p.live(); !slices.Equal(got, []int{0, 1, 2}) {
		t.Errorf("mutating snapshot changed live resources to %v", got)
	}
	for _, l := range leases {
		if err := l.close(); err != nil {
			t.Fatal(err)
		}
	}
	if got := p.live(); len(got) != 0 {
		t.Errorf("live after closing all leases = %v, want empty", got)
	}
	for id := range poolSize {
		if got := ledger.Outstanding(resourceName(id)); got != 0 {
			t.Errorf("resource %d outstanding = %d, want 0", id, got)
		}
	}
}

func TestCloseBalancesLedger(t *testing.T) {
	var ledger budget.Ledger
	operations := 0
	m := fuzztape.Machine[*pool]{
		Init: func(t *fuzztape.T) *pool {
			ledger.Balanced(t)
			return newTrackedPool(&ledger)
		},
		Ops: []fuzztape.Op[*pool]{{
			Name: "close_and_reuse",
			Apply: func(t *fuzztape.T, p *pool) {
				operations++
				old, err := p.open(nil, nil)
				if err != nil {
					t.Fatalf("open: %v", err)
				}
				for range 2 {
					if err := old.close(); err != nil {
						t.Fatalf("close: %v", err)
					}
				}
				current, err := p.open(nil, nil)
				if err != nil {
					t.Fatalf("open returned resource: %v", err)
				}
				if current.id != old.id {
					t.Fatalf("reused id = %d, want %d", current.id, old.id)
				}
				if err := old.close(); err != nil {
					t.Fatalf("close old lease after reuse: %v", err)
				}
				if got := p.live(); !slices.Equal(got, []int{current.id}) {
					t.Fatalf("old lease closed current resource: live = %v", got)
				}
				if got := ledger.Outstanding(resourceName(current.id)); got != 1 {
					t.Fatalf("current resource outstanding = %d, want 1", got)
				}
				for range 2 {
					if err := current.close(); err != nil {
						t.Fatalf("close current lease: %v", err)
					}
				}
			},
		}},
		MaxOps: 1,
	}
	m.Replay(t, []byte{0})
	if operations != 1 {
		t.Fatalf("operations = %d, want 1", operations)
	}
}
