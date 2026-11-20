package leasepool

import (
	"errors"
	"fmt"
)

const poolSize = 3

var errExhausted = errors.New("pool exhausted")

// A pool lends three reusable resource identities. The onAcquire and
// onRelease hooks stand in for allocating and freeing the underlying
// resource when an identity transitions between free and held. Nil hooks
// are no-ops. A pool and its leases are used by one goroutine at a time.
type pool struct {
	held      [poolSize]bool
	onAcquire func(id int)
	onRelease func(id int)

	// leakOnInitError plants the missing error-path release for the canary:
	// it clears p.held[id] without calling onRelease, so the pool's own
	// live-slot table stays consistent while the underlying resource leaks.
	leakOnInitError bool
}

func newPool(onAcquire, onRelease func(id int)) *pool {
	return &pool{
		onAcquire: onAcquire,
		onRelease: onRelease,
	}
}

// open acquires a free resource, then initializes it before returning its
// lease. Nil callbacks succeed. Exhaustion does not call either callback;
// failed acquisition does not call initialize.
func (p *pool) open(acquire func() error, initialize func(int) error) (*lease, error) {
	id := -1
	for i, held := range p.held {
		if !held {
			id = i
			break
		}
	}
	if id < 0 {
		return nil, errExhausted
	}
	if acquire != nil {
		if err := acquire(); err != nil {
			return nil, fmt.Errorf("acquire resource: %w", err)
		}
	}
	p.held[id] = true
	if p.onAcquire != nil {
		p.onAcquire(id)
	}
	if initialize != nil {
		if err := initialize(id); err != nil {
			if p.leakOnInitError {
				p.held[id] = false
			} else {
				p.release(id)
			}
			return nil, fmt.Errorf("initialize resource %d: %w", id, err)
		}
	}
	return &lease{pool: p, id: id}, nil
}

func (p *pool) release(id int) {
	p.held[id] = false
	if p.onRelease != nil {
		p.onRelease(id)
	}
}

// live returns the identities currently held, in ascending order.
func (p *pool) live() []int {
	var ids []int
	for id, held := range p.held {
		if held {
			ids = append(ids, id)
		}
	}
	return ids
}

// A lease owns one acquisition, even if its identity is reused later.
type lease struct {
	pool   *pool
	id     int
	closed bool
}

// close returns the resource once. Closing an already closed lease succeeds.
func (l *lease) close() error {
	if !l.closed {
		l.closed = true
		l.pool.release(l.id)
	}
	return nil
}
