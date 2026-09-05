// Package cachedstore is a concurrent front end over a walstore.Store.
//
// A walstore.Store is not safe for concurrent use, so the obvious way
// to share one is a mutex. The obvious optimization on top of that is
// a read cache: readers take the live keys out of an atomic pointer
// and never touch the lock at all. Publishing that snapshot is where
// the interesting mistakes live, and getting it wrong is not a state
// any single-threaded invariant can see — every read returns a value
// some write really did store, and only the order rules it out.
//
// The package exists to be checked for linearizability. Its
// operations are yield-instrumented for a fuzztape scheduler, so the
// interleaving is a tape decision and a violation shrinks to the
// shortest schedule that causes it; see machine_test.go.
package cachedstore
