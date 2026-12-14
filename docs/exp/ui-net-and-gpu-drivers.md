---
title: UI, Network & GPU Drivers
description: Nested-module fuzztape-ext drivers for headless browsers, terminal TUIs, macOS Accessibility, Linux netem, CPU-only CUDA mocks, and NVBit GPU coverage.
---

These six nested modules in [`github.com/tmc/fuzztape-ext`](https://github.com/tmc/fuzztape-ext) bring `fuzztape`'s stateful shrinking and replay to interactive UIs, real kernel packet shapers, and GPU runtimes.

## `browsertest`: headless Chromium/Brave + fetch reordering

`github.com/tmc/fuzztape-ext/browsertest` manages a single headless Chromium-family browser (preferring Brave on macOS, falling back to Chrome/Chromium on `PATH`) via `chromedp`, calling `Browser.Reset` between cases to clear storage and reload the target page.

Its standout primitive is `Gate`, which wraps an `http.Handler` on a local `httptest.Server` so in-flight browser `fetch` requests pause on the server until a `fuzztape.Op` releases them in any tape-chosen order:

The tape controls the release order. The browser still schedules its own
work. [Replay a stale profile](../browser.md) to see how to check the DOM
after the replies settle. Use `ExportCDPScript` or `WriteCDPScriptFile`
to export script steps. To see which code a click reached, try
[the webcover checkout](../webcover.md).

## `tuitest`: headless PTY & VT100 terminal apps

The `github.com/tmc/fuzztape-ext/tuitest` driver launches interactive applications in a fresh PTY with a terminal emulator. It sets defaults including `TERM=xterm-256color` and `NO_COLOR=1`.

```go
term, err := tuitest.Start(ctx, cfg, "./myapp")
ops := []fuzztape.Op[*state]{
	tuitest.KeyOp("nav", getTerm, "down", "up", "enter", "esc"),
	tuitest.TypeOp("type", getTerm, genText),
	tuitest.ResizeOp("resize", getTerm, [][2]int{{80, 24}, {120, 40}}),
}
```

After sending input or resizing, the driver waits for a quiet interval.
The application can still have work pending. Use `Term.String()` to
record the screen, and check for a visible result as in the
[stuck help dialog](../terminal.md).

## `macostest`: native macOS Accessibility (AX) driver

`github.com/tmc/fuzztape-ext/macostest` drives native macOS desktop applications through the Accessibility (AX) API on `darwin` (compiling cleanly to an `ErrUnsupported` stub on non-darwin platforms).

```go
if !macostest.Trusted() {
	t.Skip("accessibility permission not granted")
}
app, err := macostest.Launch(ctx, macostest.Config{Path: binaryPath})
defer app.Close()
```

Op helpers (`PressOp`, `KeyOp`, `SetValueOp`) target UI elements via `Selector{Role, Title, ...}` and print a trimmed AX tree on failure.

## `netemtest`: Linux `tc netem` packet impairments

`github.com/tmc/fuzztape-ext/netemtest` applies real Linux kernel `tc netem` impairments (delay, loss, duplication, reordering, rate limits) to a network device from a `fuzztape` tape, so a shrunk failure names the exact impairment and op that broke a protocol (e.g., QUIC or custom UDP/TCP servers).

```go
link := &netemtest.Link{Dev: "lo", Seed: 1}
// Call link.Setup() once per isolated netns; reset with link.Set per case.
```

> [!WARNING]
> Never point `netemtest.Link` at a host network namespace device. Run only inside a dedicated container (`--network=none --cap-add=NET_ADMIN`) or test-owned network namespace, with Linux and `iproute2 >= 6.15` (required for deterministic netem PRNG seeds).

## `cudatest`: CPU-only in-memory mock CUDA Driver API

`github.com/tmc/fuzztape-ext/cudatest` provides a deterministic, zero-GPU `MockBackend` implementing synthetic 64-bit device addresses, VRAM caps, leak and double-free tracking, one-shot `CUResult` fault injection, async-copy poisoning, and optional Go `KernelFunc` stubs.

- **Op helpers:** `FailOp` (inject errors on the Nth CUDA call), `NotReadyOp` (return `CUDAErrorNotReady` on stream/event queries), `PoisonOp` (poison un-synchronized async DtoH copies), and `CheckClean` (assert zero leaked allocations on teardown).
- **Reset speed:** `MockBackend.Reset()` clears per-case state in place in microseconds, enabling high-throughput stateful fuzzing of CUDA wrappers on laptops and CPU-only CI.

## `nvbitcover`: GPU kernel coverage via external NVBit

`github.com/tmc/fuzztape-ext/nvbitcover` collects real GPU kernel basic-block and CFG-edge coverage using an external NVIDIA NVBit installation (`NVBIT_PATH`) and clean-room C++/CUDA instrumentation glue. NVBit itself is never vendored or redistributed.

- `BuildTool` compiles `libnvbit_bb_cov.so` into a caller-supplied output directory (skipping cleanly when `NVBIT_PATH` or `nvcc` is absent).
- Parsed `CoverageMap` values expose a deterministic `Digest`, hit-bucketed counters (`Counters`, `FoldCounters` into `DefaultExtCovSlots = 4096`), and fail-closed liveness checks for steering GPU fuzzers.

## Run without special hardware

The CUDA mock is the host-only starting point. Run it from a
`github.com/tmc/fuzztape-ext` checkout (not the `fuzztape-examples` root):

```sh
(cd cudatest && GOWORK=off go test -count=1 .)
```

Expected passing output on Go 1.26:

```text
--- PASS: TestMockBackendDeviceAndContexts (0.00s)
ok  github.com/tmc/fuzztape-ext/cudatest
```

That test needs no GPU. This docs pass did not run the Linux network
namespace, Accessibility, browser, PTY or NVBit integrations. Those results
remain host-specific until their own module tests execute on the required
platform.
