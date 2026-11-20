// Package leasepool demonstrates resource ownership across acquisition,
// initialization, and close with a three-resource pool.
//
// The pool accepts acquire and release hooks and has no test-library
// dependency. Its fuzztape tests wire budget.Ledger through those hooks,
// compare live identities and callback ordering against a reference model,
// and show that a leak the pool's own live view cannot see is caught by
// budget.Ledger.Balanced.
package leasepool
