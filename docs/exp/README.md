---
title: Experimental Packages (fuzztape-exp)
description: Overview of the 22 experimental tools, oracles, and system drivers in github.com/tmc/fuzztape-exp.
---

The `fuzztape-exp` repository (`github.com/tmc/fuzztape-exp`) is the experimental
companion repository for Fuzztape. Packages live there while their APIs
settle. Read the package's own `go.mod` before importing it. The root tools
and the larger drivers are separate modules.

> [!NOTE]
> `fuzztape-exp` carries no compatibility promise. APIs may change or move between commits. Core `fuzztape` stays zero-dependency; `fuzztape-exp` isolates heavier drivers in nested Go modules.

## Start with a question

| If the test needs to… | Read |
| --- | --- |
| Prove its oracle can fail | [Oracles and core tools](oracles-and-tools.md) |
| Drive a workflow, controller, authorization engine or CLI | [Application drivers](app-and-cloud-drivers.md) |
| Drive a browser, terminal, macOS app, Linux network or GPU API | [UI, network and GPU drivers](ui-net-and-gpu-drivers.md) |
| Combine a browser with the example server | [Checkout example](../../fullstackshop/README.md) |

## Repository layout

`fuzztape-exp` splits into two tiers so importing a lightweight oracle never pulls in a Kubernetes, Temporal, or Chromium dependency tree:

- **Root module packages (10):** pure-Go tools, oracles, and shims in the root `go.mod` (depending only on the Go standard library and `github.com/tmc/fuzztape`).
- **Nested-module drivers (12):** each driver lives in its own top-level directory with its own `go.mod` and release tags (`<driver>/vX.Y.Z`), using an OpenTelemetry-style `<domain>test` naming convention.

## Quick index

### Oracles, linting & core tools ([full guide](oracles-and-tools.md))

| Package | What it solves | Key entry points |
| :--- | :--- | :--- |
| `mutant` | Prove your `Machine` can actually fail (anti-vacuity) | `Score`, `Require`, `Catch`, `Plant` |
| `ltl` | Linear temporal properties (`Always`, `Eventually`, `Next`, `Implies`) | `NewMonitor`, `Now`, `Always`, `Eventually` |
| `linearize` | Check concurrent histories against a sequential model | `Check`, `CheckWithOrder`, `CheckContext` |
| `distribution` | Pearson chi-squared test on generator outcome distributions | `Compare`, `Check` |
| `flaky` | Measure replay hit rates (`N/M`) and shrink flaky failures | `Replay`, `ReplayToken`, `Shrink` |
| `decay` | Static AST lint for zombie tests, unchecked `Machine`s, deleted tests | `ScanDir`, `ScanCommit` |
| `suitehealth` | Per-test `-covermode=set` flake detection (`R=3`) and overlap report | `ChangedTests`, `ParseProfile`, `FormatReport` |
| `pipenet` | In-memory `net.Pipe` HTTP listener for `testing/synctest` bubbles | `Listener`, `DrawFault`, `EventReader` |
| `schedule` | Up-front schedule drawing for schedule-then-run drivers | `Draw`, `DrawSlice`, `Schedule` |
| `shims/hegel` | Drop-in `hegel-go` import shim backed by pure-Go `fuzztape` | `Test`, `RunStateful`, `Draw` |

### Application, protocol & cloud drivers ([full guide](app-and-cloud-drivers.md))

| Driver module | Target domain | Architecture |
| :--- | :--- | :--- |
| `temporaltest` | Temporal workflows (`go.temporal.io/sdk`) | Schedule-then-run (`Draw` → `Run`, plus `ReplayCompat`, `RunWithWorkerCrash`) |
| `authztest` | ReBAC authorization engines & OpenFGA models (`openfgatest`) | `Schema`, `RefEngine`, `Draw`, `Verify` |
| `controllertest` | Kubernetes `controller-runtime` reconcilers | Schedule-then-run (`Draw` → `Run`, plus `RunManager` for `envtest`) |
| `rafttest` | In-process `go.etcd.io/raft/v3` clusters + TLA+ trace validation | `Cluster` ops + `fuzztape/tlaplus` safety checks |
| `clitest` | Go CLIs with `-cover` feedback → `rsc.io/script` txtar synthesis | `Build`, `Session`, `Emit`, `Synthesize` |
| `machinegen` | Generate a `fuzztape.Machine` skeleton from a Go type's methods | `Generate(Config{Package, TypeName})` |

### UI, network & GPU drivers ([full guide](ui-net-and-gpu-drivers.md))

| Driver module | Target domain | Core primitive |
| :--- | :--- | :--- |
| `browsertest` | Headless Chromium/Brave (`chromedp`) + async fetch reordering | `Open`, `Browser.Reset`, `Gate`, `ExportCDPScript` |
| `tuitest` | Interactive terminal apps over headless PTY + VT100 | `Start`, `KeyOp`, `TypeOp`, `ResizeOp`, `Term.String` |
| `macostest` | Native macOS apps via Accessibility (AX) API (`darwin`) | `Trusted`, `Launch`, `PressOp`, `KeyOp`, `SetValueOp` |
| `netemtest` | Linux `tc netem` packet impairments in isolated netns | `Link.Setup`, `Link.Set(Impairment)` |
| `cudatest` | CPU-only in-memory mock CUDA Driver API backend | `NewMockBackend`, `FailOp`, `NotReadyOp`, `PoisonOp`, `CheckClean` |
| `nvbittest` | GPU kernel basic-block & CFG-edge coverage via external NVBit | `BuildTool`, `CoverageMap`, `EdgeIndex` |

## Shared driver conventions

Every `*test` driver in `fuzztape-exp` follows four rules so shrunk failures look familiar across domains:

1. **Determinism first.** Randomness is drawn from `*fuzztape.T` up front (schedule-then-run) or inside deterministic ops—never from wall clocks or background callbacks—so `v0.6.0` verified `ft1_` replay tokens replay cleanly.
2. **Settle, don't sleep.** Interactive drivers (`browsertest`, `tuitest`, `macostest`) wait for quiet/idle states with bounded timeouts rather than fixed `time.Sleep` calls.
3. **Readable failure states.** Driver state types implement `String() string` (a normalized terminal screen, trimmed AX tree, or event timeline), so `fuzztape v0.6.0` populates `Record.State` and prints what happened after each shrunk op automatically.
4. **Proved with planted bugs.** Every driver is validated against planted bugs that fail first and shrink before trusting green runs.

> [!NOTE]
> `flaky` and `linearize` in `fuzztape-exp` complement core `fuzztape v0.6.0`'s `Machine.Shrink`/confirmation replays and `linear`/`sched.Explore` (DPOR) packages.

## Verify the lightweight packages

From a `fuzztape-exp` checkout whose `go.work` points at the candidate,
run focused tests before choosing an API.

```sh
go test -count=1 ./mutant ./schedule ./ltl
(cd cudatest && GOWORK=off go test -count=1 .)
(cd machinegen && go test -count=1 -run '^TestGenerateRealStdlibTypes$' .)
```

This docs pass verified `mutant.TestCatchDeterministic`,
`schedule.TestDrawSlice`, `ltl.TestMonitor`,
`cudatest.TestMockBackendDeviceAndContexts` and the three standard-library
types in `machinegen.TestGenerateRealStdlibTypes`. Those checks establish the
named paths only. The browser, Linux, cloud and GPU integrations require their
own hosts or services.
