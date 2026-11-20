// Package walreset models SQLite's historical WAL-reset race.
//
// It is a deliberately small, yield-instrumented model of the
// write-ahead log and database page array involved in checkpointing
// and WAL resets. It exists to make the interleaving reproducible by a
// fuzztape scheduler; it is not an SQLite driver.
package walreset
