// Package walreset models the WAL-reset race that SQLite fixed in
// version 3.51.3.
//
// The model holds a write-ahead log, a database page array, and the
// WAL-index backfill mark involved in checkpointing and WAL resets. It
// is small and yield-instrumented, so a fuzztape scheduler can
// reproduce the interleaving in which a checkpoint misses a reset and
// marks frames as copied that never reached the database. It is a
// model, not an SQLite driver. See README.md for how it maps to
// SQLite's description of the bug, and what it leaves out.
package walreset
