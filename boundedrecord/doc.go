// Package boundedrecord demonstrates a length-prefixed record decoder with
// a 256-byte payload limit. Read consumes one record from an io.Reader.
//
// The tests build, append, truncate, and mutate frames with fuzztape,
// decode multi-record and fault-injected streams against a byte-slice
// reference parser, and use budget.Alloc to catch a planted
// allocation-before-validation bug. A unit test measures that Read never
// allocates a payload it rejects, at every oversized length.
package boundedrecord
