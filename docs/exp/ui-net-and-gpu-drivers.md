---
title: UI, Network & GPU Drivers
description: Nested-module fuzztape-exp drivers for headless browsers, terminal TUIs, macOS Accessibility, Linux netem, CPU-only CUDA mocks, and NVBit GPU coverage.
---

These six nested modules bring `fuzztape`'s stateful shrinking and replay to interactive UIs, real kernel packet shapers, and GPU runtimes.

## `browsertest` — headless Chromium/Brave + fetch reordering

`github.com/tmc/fuzztape-exp/browsertest` manages a single headless Chromium-family browser (preferring Brave on macOS, falling back to Chrome/Chromium on `PATH`) via `chromedp`, calling `Browser.Reset` between cases to clear storage and reload the target page.

Its standout primitive is `Gate`, which wraps an `http.Handler` on a local `httptest.Server` so in-flight browser `fetch` requests pause on the server until a `fuzztape.Op` releases them in any tape-chosen order:

- **Why it matters:** client-side async UI races (stale search responses overwriting newer ones, double-submit cart bugs) become 100% deterministic and replay identically under `-fuzztape.replay`.
- **Standalone artifacts:** `ExportCDPScript` / `WriteCDPScriptFile` export shrunk runs as replayable CDP scripts.

## `tuitest` — headless PTY & VT100 terminal apps

`github.com/tmc/fuzztape-exp/tuitest` launches interactive terminal applications (such as `bubbletea` or `tview` apps) inside a fresh PTY with a deterministic environment (`TERM=xterm-256color`, `NO_COLOR=1`) backed by a VT100 emulator.

```go
term, err := tuitest.Start(ctx, cfg, "./myapp")
ops := []fuzztape.Op[*state]{
	tuitest.KeyOp("nav", getTerm, "down", "up", "enter", "esc"),
	tuitest.TypeOp("type", getTerm, genText),
	tuitest.ResizeOp("resize", getTerm, [][2]int{{80, 24}, {120, 40}}),
}
```

Every op waits until the terminal output stream goes quiet rather than sleeping, and `Term.String()` renders the normalized screen cells so `fuzztape` prints the exact visible screen after each shrunk step.

## `macostest` — native macOS Accessibility (AX) driver

`github.com/tmc/fuzztape-exp/macostest` drives native macOS desktop applications through the Accessibility (AX) API on `darwin` (compiling cleanly to an `ErrUnsupported` stub on non-darwin platforms).

```go
if !macostest.Trusted() {
	t.Skip("accessibility permission not granted")
}
app, err := macostest.Launch(ctx, macostest.Config{Path: binaryPath})
defer app.Close()
```

Op helpers (`PressOp`, `KeyOp`, `SetValueOp`) target UI elements via `Selector{Role, Title, ...}` and print a trimmed AX tree on failure.

## ![Linux Beak](../assets/brand/linux-beak.svg) `netemtest` — Linux `tc netem` packet impairments

`github.com/tmc/fuzztape-exp/netemtest` applies real Linux kernel `tc netem` impairments (delay, loss, duplication, reordering, rate limits) to a network device from a `fuzztape` tape, so a shrunk failure names the exact impairment and op that broke a protocol (e.g., QUIC or custom UDP/TCP servers).

```go
link := &netemtest.Link{Dev: "lo", Seed: 1}
// Call link.Setup() once per isolated netns; reset with link.Set(netemtest.Impairment{}) per case.
```

> [!WARNING]
> Never point `netemtest.Link` at a host network namespace device. Run only inside a dedicated container (`--network=none --cap-add=NET_ADMIN`) or test-owned network namespace, with Linux and `iproute2 >= 6.15` (required for deterministic netem PRNG seeds).

## `cudatest` — CPU-only in-memory mock CUDA Driver API

`github.com/tmc/fuzztape-exp/cudatest` provides a deterministic, zero-GPU `MockBackend` implementing synthetic 64-bit device addresses, VRAM caps, leak and double-free tracking, one-shot `CUResult` fault injection, async-copy poisoning, and optional Go `KernelFunc` stubs.

- **Op helpers:** `FailOp` (inject errors on the Nth CUDA call), `NotReadyOp` (return `CUDAErrorNotReady` on stream/event queries), `PoisonOp` (poison un-synchronized async DtoH copies), and `CheckClean` (assert zero leaked allocations on teardown).
- **Reset speed:** `MockBackend.Reset()` clears per-case state in place in microseconds, enabling high-throughput stateful fuzzing of CUDA wrappers on laptops and CPU-only CI.

## `nvbittest` — GPU kernel coverage via external NVBit

`github.com/tmc/fuzztape-exp/nvbittest` collects real GPU kernel basic-block and CFG-edge coverage using an external NVIDIA NVBit installation (`NVBIT_PATH`) and clean-room C++/CUDA instrumentation glue—NVBit itself is never vendored or redistributed.

- `BuildTool` compiles `libnvbit_bb_cov.so` into a caller-supplied output directory (skipping cleanly when `NVBIT_PATH` or `nvcc` is absent).
- Parsed `CoverageMap` values expose a deterministic `Digest`, hit-bucketed counters (`Counters`, `FoldCounters` into `DefaultExtCovSlots = 4096`), and fail-closed liveness checks for steering GPU fuzzers.

## Run without special hardware

The CUDA mock is the host-only starting point.

```sh
(cd cudatest && GOWORK=off go test -count=1 .)
```

Verified output for the focused device and context test on Go 1.26.3 and
macOS arm64:

```text
--- PASS: TestMockBackendDeviceAndContexts (0.00s)
ok  github.com/tmc/fuzztape-exp/cudatest
```

That test needs no GPU. This docs pass did not run the Linux network
namespace, Accessibility, browser, PTY or NVBit integrations. Those results
remain host-specific until their own module tests execute on the required
platform.
