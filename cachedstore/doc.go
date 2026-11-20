// Package cachedstore is a concurrent front end over a walstore.Store.
//
// A walstore.Store is not safe for concurrent use, so the obvious way
// to share one is a mutex. The obvious optimization on top of that is
// a read cache: readers take the live keys out of an atomic pointer
// and never touch the lock at all. Publishing that snapshot outside
// the lock is where the interesting mistakes live: two concurrent
// writers can publish snapshots out of order, leaving the cache with
// an older view than a write that has already returned. No
// single-threaded test can see that bug — every sequential call leaves
// the cache up to date.
//
// The package exists to be checked for linearizability. Its
// operations are yield-instrumented for a fuzztape scheduler, so the
// interleaving is a tape decision and a violation shrinks to the
// shortest schedule that causes it; see machine_test.go.
package cachedstore
