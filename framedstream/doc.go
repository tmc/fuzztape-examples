// Package framedstream demonstrates testing framed I/O with a byte-stream
// reference and tape-driven faults. Its tests exercise append, flush, retry,
// and read operations on bounded messages, including partial progress with
// errors and writes that make no progress.
//
// The implementation is private to the example. The normal machine and fuzz
// target use the fixed writer; a subprocess test enables a planted bug that
// drops the unwritten suffix after a short write.
package framedstream
