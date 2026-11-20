// Package workqueue is a bounded concurrent FIFO, checked for
// linearizability with fuzztape's sched and linear packages.
//
// The queue holds three integers. Enqueue reports whether an item fit;
// dequeue returns the oldest item or reports an empty queue. The tests
// compare completed concurrent histories with a small reference FIFO.
// Two planted mutants serve as negative controls. One returns the
// newest item. The other splits dequeue into two critical sections,
// and fails only when calls interleave. The types are private because
// the package exists to be tested.
package workqueue
