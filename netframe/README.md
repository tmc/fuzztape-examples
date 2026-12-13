---
title: Retry a counter request
description: "A lost reply must never cause a second increment."
---

A lost reply must never cause a second increment. The `netframe` test uses `faults.Conn`.

## Run the test

From the [examples root](../docs/quickstart.md#use-the-examples-checkout), run the following command.

```sh
go test -count=1 -v ./netframe -run '^TestNetFrameCanary$'
```

Output excerpt from Go 1.26.3 on macOS arm64.

```text
--- PASS: TestNetFrameCanary (0.02s)
```

The connection and the request have different lifetimes. Redial after a transport failure and keep the request ID.

## Contract

`Client` sends length-delimited `Add(key, delta)` and `Get(key)` frames
to `Server` over a persistent stream connection. Each `Add` carries a
client-assigned request ID, and `Server` deduplicates retried IDs.

On any transport failure — read or write timeout (`os.ErrDeadlineExceeded`
/ `net.Error.Timeout()`), read or write half-close (`io.EOF` /
`net.ErrClosed`), short write, or a mid-reply cut (`FailReadAfter`) —
the client must:

1. Close and discard the broken connection (never reuse a connection
   whose stream may still hold unread reply bytes).
2. Redial and retry using the **original** request ID so a mutation
   committed before the fault is never applied twice.

## How `faults.Conn` is wired

`machine_test.go` wraps each dialed connection in `faults.NewConn(c)`
and registers `faults.ConnOp` as an op on `fuzztape.Machine`. A single
`ConnOp` draws from all six network fault modes:

- `TimeoutRead` (`os.ErrDeadlineExceeded`)
- `TimeoutWrite` (`os.ErrDeadlineExceeded`)
- `HalfCloseRead` (`io.EOF` on subsequent reads)
- `HalfCloseWrite` (`net.ErrClosed` on subsequent writes)
- `ShortWrite` (partial prefix + error)
- `FailReadAfter` (cut a read after `n` bytes, landing mid-reply after
  the server has already committed)

A companion `reset_faults` op exercises `Conn.Reset()`.

## Planted bugs (negative controls)

`TestNetFrameCanary` in `canary_test.go` proves the harness catches two
distinct transport-retry bugs organically via `internal/canarytest`:

1. **`reuse-on-timeout`** (`reuseOnTimeout: true`): treats a read
   timeout as transient and leaves the connection open instead of
   closing and redialing. Caught by `ConnOp`'s `TimeoutRead`.
2. **`new-id-on-retry`** (`newIDOnRetry: true`): allocates a fresh
   request ID when retrying after a transport error. When `FailReadAfter`,
   `TimeoutRead`, or `HalfCloseRead` interrupts a reply *after* the
   server committed `Add`, the retry applies the delta twice and breaks
   the reference balance oracle.

[Next, check concurrent FIFO calls](../workqueue/README.md)
