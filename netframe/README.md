---
title: netframe — Framed RPC over net.Conn
description: "Framed counter RPC client and server over net.Conn tested with faults.Conn, faults.ConnOp, and FailReadAfter."
---

A framed counter RPC client and server over `net.Conn` tested with
`faults.Conn`, `faults.ConnOp`, and `faults.Conn.FailReadAfter`.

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

Sticky `FailReadAfter` safety: on `fuzztape` `main` (`20c41a6`),
`(*faults.Conn).FailReadAfter` delegates to `(*faults.ReadWriter).Read`,
which returns the armed error stickily until `Reset()`. Independently,
`netframe` reads fixed-size frames directly via `io.ReadFull` (no
`bufio.Reader`) and closes the connection on any read error.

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

## Running it

```sh
go test -race -v ./netframe/
go test -run '^$' -fuzz '^FuzzNetFrame$' -fuzztime 15s ./netframe/
```

Tested with `go1.27.0` on `darwin/arm64` against local `fuzztape`
`main` (`20c41a6`, via `replace github.com/tmc/fuzztape => ../fuzztape`),
`go test -race -v ./netframe/` produces:

```text
=== RUN   TestNetFrameCanary/reuse-on-timeout
    canary_test.go:50: reuse-on-timeout discovered and shrunk to 22 bytes ([get conn_fault get]): Get("a") failed: i/o timeout
=== RUN   TestNetFrameCanary/new-id-on-retry
    canary_test.go:50: new-id-on-retry discovered and shrunk to 21 bytes ([get conn_fault add]): Add("a", -3) = -6, want -3
--- PASS: TestNetFrameCanary (0.35s)
--- PASS: TestNetFrame (1.94s)
--- PASS: FuzzNetFrame (0.00s)
--- PASS: Example (0.00s)
```
