// Package workqueue demonstrates linearizability testing of a bounded
// concurrent FIFO using fuzztape's scheduler and sequential specification.
//
// The queue holds three integers. Enqueue reports whether an item fits;
// dequeue returns the oldest item or reports an empty queue. Tests compare
// completed concurrent histories with a small, comparable reference state.
// A deterministic canary proves that the specification rejects a planted
// newest-first ordering bug. The implementation types are kept private
// because this package is a testing example.
package workqueue
