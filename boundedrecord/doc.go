// Package boundedrecord demonstrates a length-prefixed record decoder with
// a 256-byte payload limit. Read consumes one record from an io.Reader.
//
// The tests build, append, truncate, and mutate frames with fuzztape, decode
// multi-record and fault-injected streams against a byte-slice reference
// parser, and use budget.Alloc to detect a planted allocation-before-validation
// bug. The two-byte length field bounds even the planted variant's requested
// payload length to 65535 bytes.
package boundedrecord
