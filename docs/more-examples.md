---
title: More examples
description: Find a test to adapt, a driver for your system, or the measurements behind a native coverage example.
---

Start with the [five featured examples](../README.md#examples-by-problem)
for a walkthrough. For a specific testing problem, pick the closest
contract below.

| What must hold? | Example |
| --- | --- |
| Transfers conserve money | [Ledger](../transferledger/README.md) |
| Checkout totals agree across layers | [Shop](../fullstackshop/README.md) |
| A retry increments a counter once | [Network faults](../netframe/README.md) |
| HTTP responses agree with stored state | [Notes API](../httpapi/README.md) |
| A failed operation releases its resources | [Lease pool](../leasepool/README.md) |
| A decoder stays within its allocation budget | [Bounded records](../boundedrecord/README.md) |
| Reset invalidates old checkpoints | [Log reset](../walreset/README.md) |
| Readers see snapshots in order | [Snapshot cache](../cachedstore/README.md) |

## When the test needs a Linux guest

Use `crashfs.FS`, `faults.FS`, or `faults.Conn` when your Go code accepts a
filesystem or a connection. If the behavior depends on what a compiled
program does after a restart, try
[fuzztape-linux](https://tmc.github.io/fuzztape-linux/)
([source](https://github.com/tmc/fuzztape-linux)).

Its write-ahead log example runs a shell program in a Linux guest.
Append a record, tear the last write and restart the guest on the same
mounted files. A single read reveals whether recovery accepted the
incomplete record. Release `v0.4.1` installs with a single command
(`go get github.com/tmc/fuzztape-linux/linuxtest@v0.4.1`) with no
`go-linux` `replace` directive required; see the
[fuzztape-linux docs](https://tmc.github.io/fuzztape-linux/) for guest
requirements and examples.

## Drivers and coverage

Browse [experimental drivers](exp/README.md) for interfaces outside the
core library. For native code, [choose a coverage setup](fuzzing-c-libraries.md)
or inspect the recorded results for [C with libFuzzer](../c-libfuzzer/EVIDENCE.md),
[C with Go](../ccoverexample/EVIDENCE.md) and [Swift](../swiftcoverexample/EVIDENCE.md).
