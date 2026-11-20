// Package ttlcache demonstrates model-based testing of cache expiration with
// fuzztape.
//
// The cache supports put, update, get, delete, and advance operations. Time is an
// explicit logical clock: an entry expires when now >= its deadline, and a zero
// TTL makes an entry absent immediately. Refreshing an entry replaces its value
// and deadline; an older expiration must not remove the refreshed value.
//
// Tests compare the cache with an independent model after each operation. All
// operations run sequentially, and only advance changes the clock, so replay
// requires no wall-clock sleeps. The implementation is kept unexported because
// this package is a testing example.
package ttlcache
