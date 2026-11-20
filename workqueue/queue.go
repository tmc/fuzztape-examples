package workqueue

import "sync"

const capacity = 3

type mutantMode int

const (
	mutantNone mutantMode = iota
	// mutantLIFO removes the newest occupied slot instead of the head.
	// It preserves the item count and never races, but violates FIFO order
	// even sequentially.
	mutantLIFO
	// mutantSplitDequeue reads the head value under mu, unlocks, yields,
	// and removes the head in a second critical section. Single-threaded
	// it matches the fixed FIFO exactly; under concurrent interleaving two
	// dequeues can observe the same item, violating linearizability while
	// remaining data-race-free under -race.
	mutantSplitDequeue
)

// A queue is a bounded FIFO. The zero value is empty and ready to use.
// All queue state is protected by mu, including in the faulty variants.
// Configure yield and mutant before sharing the queue.
type queue struct {
	mu    sync.Mutex
	items [capacity]int
	head  int
	n     int

	yield  func()
	mutant mutantMode
}

// enqueue appends value, reporting false if the queue is full.
func (q *queue) enqueue(value int) bool {
	// Never park while holding mu: another scheduled worker could need
	// the lock, preventing the scheduler from reaching its next step.
	if q.yield != nil {
		q.yield()
	}
	q.mu.Lock()
	ok := q.n < capacity
	if ok {
		q.items[(q.head+q.n)%capacity] = value
		q.n++
	}
	q.mu.Unlock()
	if q.yield != nil {
		q.yield()
	}
	return ok
}

// dequeue removes the oldest value, or returns (0, false) when empty.
func (q *queue) dequeue() (int, bool) {
	if q.yield != nil {
		q.yield()
	}
	if q.mutant == mutantSplitDequeue {
		return q.dequeueSplit()
	}
	q.mu.Lock()
	var value int
	ok := q.n > 0
	if ok {
		i := q.head
		if q.mutant == mutantLIFO {
			i = (q.head + q.n - 1) % capacity
		} else {
			q.head = (q.head + 1) % capacity
		}
		value = q.items[i]
		q.items[i] = 0
		q.n--
	}
	q.mu.Unlock()
	if q.yield != nil {
		q.yield()
	}
	return value, ok
}

func (q *queue) dequeueSplit() (int, bool) {
	q.mu.Lock()
	if q.n == 0 {
		q.mu.Unlock()
		if q.yield != nil {
			q.yield()
		}
		return 0, false
	}
	value := q.items[q.head]
	q.mu.Unlock()
	if q.yield != nil {
		q.yield()
	}
	q.mu.Lock()
	if q.n > 0 {
		q.items[q.head] = 0
		q.head = (q.head + 1) % capacity
		q.n--
	}
	q.mu.Unlock()
	if q.yield != nil {
		q.yield()
	}
	return value, true
}
