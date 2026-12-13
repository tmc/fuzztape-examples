// Package netframe demonstrates testing a framed RPC client and server over
// [net.Conn] with tape-armed network faults from [github.com/tmc/fuzztape/faults].
//
// A [Client] sends length-delimited counter mutations ([Client.Add]) and reads
// ([Client.Get]) to a [Server] over a stream connection. Each mutation carries
// a client-assigned request ID so retries after a mid-reply timeout, half-close,
// or truncated read do not double-apply an already-committed delta.
//
// The default tests and fuzz target run against the fixed client using
// [faults.Conn] and [faults.ConnOp]. Subprocess canary tests enable two planted
// bugs: reusing a connection after a read timeout instead of redialing, and
// allocating a fresh request ID on retry.
package netframe
