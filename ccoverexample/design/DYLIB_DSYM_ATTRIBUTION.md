---
title: "Design: dSYM Attribution"
description: Proposed reporting design for mapping sanitizer-instrumented dylib guard IDs to source locations using matching dSYM bundles and sidecar records.
---

Status: proposed reporting extension. It does not alter the C recorder's fuzz
feedback contract and is not implemented by `ccoverexample` or `covutil`.

## Goal

Given a sanitizer-instrumented dylib, its matching source tree, and a matching
dSYM, produce a versioned sidecar that associates an executed C guard with a
source location suitable for a `covutil` diagnostic pod.

The desired output is source attribution, not an assertion that a source line
is an exact LLVM basic block. Optimized code can inline, merge, split, or
remove source constructs. Consumers must label the result `guard-attributed`
and retain the guard identity.

## Inputs

Each sidecar build requires:

- the instrumented dylib, including architecture and Mach-O UUID;
- its dSYM, whose architecture UUID exactly matches the dylib;
- the exact source revision or a source-tree digest;
- Clang version and complete command line used for the instrumented target;
- sanitizer guard identity data, and an address/PC associated with each guard;
- the recorder's bucket count and guard-ID masking rule.

On this host, `dwarfdump --uuid` is available to display per-architecture UUIDs.
`atos` accepts a dSYM/object via `-o`, an architecture via `-arch`, a runtime
load address via `-l`, and supports `-inlineFrames`. These command surfaces
were checked with their local `--help` output on 2026-08-19.

## Sidecar record

The sidecar is append-only and keyed by a complete image identity. A proposed
logical record is:

```text
image UUID, architecture, text-relative PC, guard ID, bucket,
source path, line, column, function, inline frames
```

`text-relative PC` is stored rather than an ASLR-adjusted runtime address.
At collection time, convert any runtime PC using the loaded image's base
address. At report time, symbolize only after confirming the dylib and dSYM
UUIDs and architecture match the record.

The source path is display metadata, not an authorization to read arbitrary
paths. A reporter must resolve it under a configured source root and reject a
path that escapes that root.

## Collection designs

### A. Guard-to-PC sidecar at instrumented build time

Preferred when the compiler/toolchain can emit a guard/PC table. Convert the
table into the sidecar during the build, then verify it against the dylib UUID.
This does not add work to each fuzz input.

### B. First-hit PC capture

If no build-time table is available, the C recorder may capture one PC for each
guard on its first hit and write a sidecar after the run. This is a proposal,
not an implemented feature. It requires an architecture-specific, verified way
to obtain the guard call-site PC, and thread-safe publication if targets become
concurrent. Do not assume a raw return address has the same form on every
architecture.

Neither design may put dSYM lookup, string allocation, file I/O, or Go calls in
`__sanitizer_cov_trace_pc_guard`. The existing callback is deliberately only a
mask-and-increment operation over sequential guard IDs. See
`ccoverexample/internal/ccover/recorder.c` and the
[recorder design](EXTERNAL_C_COVERAGE.md#existing-facts).

## Export to covutil

After a fuzz input is retained, the exporter resolves each relevant guard in
the sidecar and emits a synthetic coverage subject for the real C file. It
should preserve these labels:

```text
coverage_kind=guard-attributed
image_uuid=<uuid>
architecture=<arch>
source_digest=<digest>
sidecar_digest=<digest>
```

`covutil`'s current synthetic tracker creates one coverable unit and counter
per tracked location (observed in `covutil/synthetic/tracker.go`, lines 186-224). A C
exporter will likely need a small dedicated writer rather than
forcing all locations through the tracker's line-string API. That writer must
be proposed and tested in `covutil`; it is not present today.

Multiple guards may map to the same source line. Preserve individual guard IDs
in sidecar evidence, but aggregate at line display only when the consumer asks
for it. A masked feedback bucket must never be used as the reporting identity:
collisions once guards exceed the bucket count make it ambiguous.

## Acceptance tests

1. Reject a dSYM with a mismatched UUID or architecture.
2. Reject a sidecar whose source digest, dylib UUID, or compiler identity does
   not match the current report request.
3. Symbolize a known guard to a checked source line and function.
4. Replay the same retained input and obtain the same guard set and locations.
5. Demonstrate two guards sharing one feedback bucket but remaining distinct in
   the sidecar.
6. Demonstrate an inline frame is retained when the symbolizer provides one.
7. Confirm reporting runs after the fuzz decision, not in the coverage callback.

## Non-goals

- Recovering coverage for a dylib without a matching build identity.
- Claiming branch-exact or statement-exact coverage from source attribution.
- Making process crashes replayable in-process.
- Replacing the version-pinned `internal/fuzz` extension with a covutil pod.
