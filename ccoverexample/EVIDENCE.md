---
title: "Evidence: ccoverexample"
description: Provenance, overlay base hashes, mutator-seeding measurements, corpus isolation, and quarantined historical runs for the ccoverexample prototype.
---

## Provenance

* Go source commit: `2ba7d6096cea66e0bc5862ecf116d3c7ee71f0e6`.
* Overlay base SHA-256: `coverage.go`
  `e0791d9f4a351b4b62b9b5cf7774f15a71e28d9fa4ff4edd9869543de0fecdf5`;
  `fuzz.go`
  `db5a9c6f3b26220eb9fb1c144caf012a555c6adef785cb9d185426e508d9d2aa`.
* Clang at the last verified run: Apple clang 21.0.0
  (clang-2100.1.1.101), arm64-apple-darwin25.6.0.

The pinned source was rebuilt in a clean detached worktree using the installed
Go 1.27.0 bootstrap. Its command reported
`go1.28-devel_2ba7d6096c Wed Aug 19 19:32:00 2026 -0700 darwin/arm64`.

A source rebuild is not required. What the overlay pins is the content of the
two replaced files, not a commit, so any toolchain whose `coverage.go` and
`fuzz.go` hash to the values above is acceptable. Released `go1.27.0`
(`darwin/arm64`) matches both hashes verbatim, and the stock-toolchain test
suite (`scripts/test-local.sh`) is verified on `go1.27.0` with
`fuzztape v0.4.0`. Historically, `go1.27rc3` also matched both hashes and the
full overlay path was verified against it: the overlay generator accepted it,
the deterministic tests passed, an overlaid fuzz arm ran and retained inputs,
and ladder height was measurable. Neighbouring toolchains do not match —
`go1.26.2`, `go1.26.3` and a `gotip` checkout share the `coverage.go` hash but
differ in `fuzz.go`, and the generator rejects them. Whatever toolchain is
used, report the version its command prints.

## Current evidence procedure

Run `scripts/run-matrix.sh` with `CCOVER_PINNED_GO` set to a matching Go
binary (such as released `go1.27.0` or the rebuilt command). It creates fresh
copies and a `manifest.txt` under `${TMPDIR:-/tmp}` (or `CCOVER_RUN_DIR` when
set); that manifest is the authoritative evidence for that invocation. It
records:

* deterministic recorder, snapshot, replay, combined-layout, and overlay tests;
* recorder metrics: guard count, bucket count, occupancy, and collisions;
* expected rejection when the overlay hashes are checked against a drifted
  `internal/fuzz`, using a fixture built from the pinned sources rather than a
  second installed toolchain;
* binary sizes and per-arm execution counts;
* a seed-determinism check, then a Go-only and a complete-provider arm per
  seed, plus recorder-unregistered, zero-provider, and branch-removed arms;
* a ladder height per arm; and
* deterministic replay if a complete-provider arm retains a canary.

All run artifacts, including copies, archives, caches, binaries, and logs,
are below `CCOVER_RUN_DIR`, never in the source tree.

## Mutator seeding

The pinned `internal/fuzz/pcg.go` reads `GODEBUG=fuzzseed=N` in `newPcgRand`
and uses it in place of `time.Now().UnixNano()`. An earlier revision of this
document said the pinned revision had no user-controlled mutator seed; that
was wrong. Arms are now paired by seed.

A pinned mutator seed is not a reproducible run, and this was measured rather
than assumed. Two complete-provider runs at `fuzzseed=7` with an identical
`20000x` budget retained different corpora (17 versus 19 new interesting
inputs, different digests). The cause is in the coordinator: `fuzz.go` sends
each work unit with `timeout: workerFuzzDuration`, a 100ms wall-clock slice,
so machine timing decides how many executions each corpus entry receives and
therefore which entries get mutated. The seed removes one source of variance,
not all of them.

The runner measures this every time rather than asserting it. `seedcheck-a`
and `seedcheck-b` are the same arm at the same seed, and the manifest's
`seed_determinism` line compares their execution count and corpus digest. On
this host it reports `NOT-honored`, and every arm below it must be read as an
independent stochastic sample that shares a mutation stream, not as a
reproducible trial.

Making a run genuinely reproducible needs a per-input execution limit in place
of that wall-clock slice, which is a change to the same overlaid `fuzz.go`
(the `fuzzInput.limit` field already exists). That is a further experiment with
its own validation burden, not a claim made here.

Budgets are counted in executions, not seconds. A wall-clock budget is not
comparable across arms that differ in throughput by several times over, and a
seeded trial that stops on a timer is not reproducible.

## Toolchain sensitivity

Of the facts this experiment rests on, only one is pinned to a toolchain.

* The two overlay hashes are, by design. They select the exact `internal/fuzz`
  sources the two-file diff was written against.
* `GODEBUG=fuzzseed` is not: it is present in `pcg.go` in every toolchain
  sampled here, back to Go 1.21.
* Neither is the reason a seeded run still diverges: `workerFuzzDuration` is
  `100 * time.Millisecond` in all of them.
* Platform support is a separate constraint. `internal/fuzz` supplies real
  counters only under `counters_supported.go`, which covers darwin, linux,
  windows and freebsd on amd64 and arm64, with openbsd and loong64 added in
  Go 1.26. Elsewhere `coverage()` is empty, and the experiment is inert rather
  than failing.

## Corpus isolation

`go test -fuzz` caches its generated corpus under `GOCACHE/fuzz`, keyed by
package path. Every copied tree has the same package path, so a shared cache
lets each arm inherit the interesting inputs found by the arms before it. The
runner clears that directory between arms. A matrix run before this change
(`matrix-20260820-final`) did share one cache; its arm-to-arm comparison is
contaminated in favor of the arms that ran later, and it is quarantined below.

## Ladder height

Canary discovery is a rare all-or-nothing event, so a single arm reports one
bit. After each arm, `TestCorpusLadderHeight` replays every input the arm
retained and reports the deepest C-only state any of them reached. That is
graded rather than binary, so arms that find nothing remain comparable, and it
measures the mechanism's actual claim: that progressive C-only prefixes are
retained. The measurement runs after fuzzing and never feeds back into it. The
C target exposes only a state getter for this; a high-water mark kept inside
the machine would add an instrumented edge correlated with progress and hand
the fuzzer exactly the signal under test.

If no complete arm retains a canary, the manifest says that replay was not
run; it does not manufacture a success claim.

## Historical, quarantined run

Before the one-command runner existed, a manually assembled pinned-toolchain
run used `-fuzztime=30s` and separate temporary source copies. It found the
planted C-only revoked-commit bug in its complete-feedback arm after 18.24s;
Go-only, recorder-unregistered, zero-provider, and branch-removed arms had no
retained canary in that run. The minimized tape was ten bytes:
`\x03\x01\x01\x02\x02\x03\x01\x01\x02\x02`. It decodes to five `step`
operations and replayed to the same C oracle failure.

That historical result is not a current performance or control-matrix claim.
Its logs were retained only in local scratch outside the repository.
Do not combine its rates, binary sizes, or stochastic outcome with a new
manifest.

The later `matrix-20260820-final` run is quarantined for the same reason plus
one of its own: all seven of its arms shared one `GOCACHE`, so arms after the
first began from the accumulated corpus of their predecessors. Its mechanism
evidence (deterministic tests, drift rejection, binary sizes) stands; its
arm-to-arm discovery comparison does not. It also recorded `execs=unknown` for
every arm and no `recorder_metrics` line, because the runner depended on a
tool that was absent.

The pinned worker source rejects a subsequent `CoverageData` with a different
length before fuzzing, returning `unexpected size for CoverageData`. The
repository's deterministic contract test covers equal and unequal vector
lengths. This is source-backed plus model-test evidence, not a live worker-RPC
mismatch result; that remaining limitation is explicit in the manifest's
method, rather than hidden as a completed control.
