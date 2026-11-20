// Package leasepool demonstrates resource ownership across acquisition,
// initialization, and close with a three-resource pool.
//
// Production code accepts acquire and release hooks with no test-library
// dependency. Its Fuzztape tests wire budget.Ledger through those hooks,
// compare live identities and callback ordering against a reference model,
// and prove that a leak escaping pool.live() is caught by budget.Ledger.Balanced.
package leasepool
