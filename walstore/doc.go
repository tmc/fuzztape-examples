/*
Package walstore is a key-value store backed by a write-ahead log.

Every mutation is appended to a log kept in fixed-size segments on a
[Volume]; the live keys are held in memory and rebuilt by replaying
the log at [Open]. It is the shape of Redis AOF or Bitcask, small
enough to read in one sitting and complete enough to have the bugs
that shape real ones.

The package exists to be tested. Its tests are fuzztape machines, and
its git history is a walkthrough of the bugs they found: each was
introduced by an ordinary-looking commit, reproduced by a corpus file
the fuzzer shrank, and fixed by the commit after it.

# Durability

Put and Delete return once the record has been handed to the volume,
which is not the same as durable. Sync makes every record written
before it durable, and only then may the caller assume it survives a
crash. On the next Open the store holds every record written before
the last Sync, plus some prefix of the records written after it: a
crash truncates the log, so a record either made it in full or did not
make it at all.

A Put or Delete that reports an error logged nothing at all, so a
caller that retries one is not writing it twice. That holds for a
write that fell short as much as for one that never started: a
partial record is cut away rather than left in the log, where every
later Open would stop at it and the records after it — Sync or no
Sync — would be gone.

That prefix property is the whole contract. Anything weaker admits the
bug where a recovered log keeps a record but loses the one before it.

# Testing

The tests check the contract three ways:

  - against a reference map that, after a crash, accepts exactly the
    states some prefix of the unsynced records would leave
    (machine_test.go);
  - against testdata/WAL.tla, a TLA+ specification that states the same
    contract as a set of allowed states (spec_test.go);
  - under injected write, short-write, read, sync, create and truncate
    faults (faults_test.go).

Canaries plant each fixed bug back into the store and require the
machines to find it on their own (canary_test.go). README.md walks
through the machines, the bugs and the output they produce.
*/
package walstore
