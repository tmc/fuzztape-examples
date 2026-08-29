// Package walreset models SQLite's historical WAL-reset race.
//
// It is a deliberately small, yield-instrumented version of the
// checkpoint protocol. It exists to make the interleaving reproducible
// by a fuzztape scheduler; it is not an SQLite driver.
package walreset
