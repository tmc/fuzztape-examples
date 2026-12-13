---
title: Application, Protocol & Cloud Drivers
description: Nested-module fuzztape-exp drivers for Temporal workflows, OpenFGA/ReBAC, Kubernetes controllers, etcd Raft + TLA+, Go CLIs, and Machine scaffolding.
---

Each driver is a separate Go module. Run commands from that driver's
directory with `GOWORK=off` when you want to verify its declared module
dependencies instead of a local workspace.

Each driver below lives in its own nested Go module under `github.com/tmc/fuzztape-exp/<driver>` so its dependencies stay isolated.

## The schedule-then-run pattern

Workflow engines, Kubernetes reconcilers, and authorization evaluators often execute an entire run inside a single framework call where callbacks cannot safely draw from a `*fuzztape.T` tape. `temporaltest`, `controllertest`, and `authztest` all solve this with **schedule-then-run** (built on `fuzztape-exp/schedule`):

1. **Draw:** consume all randomness up front from `*fuzztape.T` into a plain data `Schedule` (timed events, faults, mutations, queries).
2. **Run:** execute the target deterministically against that `Schedule`—callbacks and mocks never read from the tape.
3. **Shrink:** `fuzztape` shrinks the tape, which shrinks the `Schedule` directly to the minimal failing timeline, and replays identically via `ft1_`.

## `temporaltest` — Temporal workflows

`github.com/tmc/fuzztape-exp/temporaltest` drives `go.temporal.io/sdk` workflows using `testsuite.TestWorkflowEnvironment` (and optional real Temporal DevServer runs via `TEMPORAL_CLI` for `ReplayCompat` and `RunWithWorkerCrash`).

```go
sched := temporaltest.Draw(ft, spec)
out := temporaltest.Run(MyWorkflow, sched, opts)
```

- **What it draws:** timed signals, updates, queries, workflow cancellation, and per-call `ActivityOutcome` sequences (success, transient error, timeout).
- **What it catches:** missing `NewDisconnectedContext` in saga compensations on cancel, lost state across `ContinueAsNew`, infinite `workflow.Await` hangs when signals arrive out of order, and broken unlock/mutex protocols.

## `authztest` (+ `openfgatest`) — ReBAC & OpenFGA models

`github.com/tmc/fuzztape-exp/authztest` has zero external engine dependencies in its core module. It defines a ReBAC `Schema` subset (direct relations, wildcards, usersets, computed usersets, tuple-to-userset, union, intersection, exclusion), a minimal `Engine` interface, an in-memory `RefEngine` oracle, and `Verify`:

```go
err := authztest.Verify(ctx, eng, schema, sched)
```

- **Engine properties checked automatically:** agreement with `RefEngine`, `Check` vs `ListObjects` vs `ListUsers` consistency, monotonicity (without exclusion), termination under cycles, and post-delete revocation freshness.
- **`authztest/openfgatest`:** adapter for real OpenFGA `.fga` / `.fga.yaml` authorization models to fuzz application-specific security intents (enrollment boundaries, tenant isolation, role inheritance across nested folders/containers).

## `controllertest` — Kubernetes `controller-runtime` reconcilers

`github.com/tmc/fuzztape-exp/controllertest` tests `sigs.k8s.io/controller-runtime` reconcilers deterministically against a fake client with no manager and no goroutines (plus `RunManager` for full `envtest` runs):

```go
sched := controllertest.Draw(ft, spec)
out := controllertest.Run(ctx, newReconciler, sched, opts)
```

- **What it draws:** external object mutations, deletions, coalesced reconcile triggers, stale-cache windows, fake-clock advances, and API faults (`409 Conflict`, `AlreadyExists`, `NotFound`, transient errors).
- **What it checks:** convergence, fixed-point idempotency, finalizer cleanup, and custom model invariants—catching nil-pointer panics, stuck `Degraded` conditions, finalizer-on-deleting-object loops, and missed-schedule wedges.

## `rafttest` — `etcd/raft` + TLA+ trace validation

`github.com/tmc/fuzztape-exp/rafttest` runs an in-process cluster of `go.etcd.io/raft/v3` `RawNode` instances under `fuzztape` ops (`campaign`, `tick`, `deliver`, `drop`, `propose`, `restart`) and checks recorded cluster traces against a Raft TLA+ specification via `github.com/tmc/fuzztape/tlaplus`:

- **Safety invariants verified per step:** `ElectionSafety`, `LogMatching`, `StateMachineSafety`, `LeaderCompleteness`, and `CommittedStability`.
- **Determinism note:** `go.etcd.io/raft/v3` draws randomized election timeouts from an unseeded package-level `globalRand`; `Cluster.Campaign` triggers elections explicitly from the tape so `ft1_` tokens replay deterministically across processes.

## `clitest` — coverage-guided Go CLI fuzzing & script synthesis

`github.com/tmc/fuzztape-exp/clitest` compiles Go CLIs with `go build -cover` (plus a counter-flushing overlay) and installs them into an `rsc.io/script` engine. Every command run through `Session.Run` reports its covered basic blocks back to `fuzztape.T.Target`.

- **`Emit`:** replays a tape twice and writes a standalone `txtar` script using only stock `rsc.io/script` commands (automatically omitting nondeterministic output that differs between the two replays).
- **`Synthesize`:** explores a `Machine`, selects a minimal set of tapes covering all stably reached blocks, shrinks each tape while preserving coverage, and emits one regression `txtar` script per tape.

## `machinegen` — `Machine` scaffolding from Go types

`github.com/tmc/fuzztape-exp/machinegen` inspects a Go type's exported methods via `golang.org/x/tools/go/packages` and generates a compilable `fuzztape.Machine` test skeleton:

```go
res, err := machinegen.Generate(machinegen.Config{
	Package:  "container/list",
	TypeName: "List",
})
```

Each supported exported method becomes one `fuzztape.Op` with type-driven argument draws, a state struct holding the value under test (plus returned pointer handles), and `TODO` hooks for your reference model and `Check` invariants.

## Run a local proof

The `machinegen` package has a host-only proof that generates, compiles and runs machines
for `container/list.List`, `sync.Map` and `strings.Builder`.

```sh
(cd machinegen && go test -count=1 -run '^TestGenerateRealStdlibTypes$' .)
```

Verified output on Go 1.26.3 and macOS arm64:

```text
--- PASS: TestGenerateRealStdlibTypes (1.38s)
    --- PASS: TestGenerateRealStdlibTypes/container/list.List (0.41s)
    --- PASS: TestGenerateRealStdlibTypes/sync.Map (0.50s)
    --- PASS: TestGenerateRealStdlibTypes/strings.Builder (0.47s)
```

The Temporal, Kubernetes, OpenFGA
and Raft drivers need their own dependency and service fixtures. Run the
package tests in the exact driver module you plan to use.
