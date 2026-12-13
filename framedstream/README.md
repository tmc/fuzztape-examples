---
title: Lose half an empty message
description: Inject a short write in a two-byte header and check exactly which bytes the writer must retry.
---

Even an empty message takes two bytes on this stream. Its length header
is `00 00`. If a write sends one byte and returns an error, the writer
owes the receiver exactly one more byte. The planted bug discards it.

## Find the smallest useful message

From the [examples root](../docs/quickstart.md#use-the-examples-checkout),
run the search and the saved regression.

```sh
go test -count=1 -v ./framedstream -run '^TestShortWrite(Canary|Regression)$'
```

Output excerpt from the discovery run

```text
mutant discovered and shrunk to 13 bytes:
    append("")
    flush
```

Those 13 bytes encode the test decisions. The message itself has no
payload. The test passes when the shrunk tape breaks the faulty writer
and the fixed writer handles it correctly.

## Follow the missing bytes

The saved regression uses `"A"` so you can distinguish the length
(`00 01`) from the payload (`41`). The tape in
`testdata/fuzz/FuzzFramedStream/short-write` drives four operations.
Here is what the fixed writer does.

| Operation | Bytes sent so far | Bytes still queued |
| --- | --- | --- |
| `append("A")` | None | `00 01 41` |
| `flush` returns `io.ErrClosedPipe` after one byte | `00` | `01 41` |
| `flush` retries the suffix | `00 01 41` | None |
| `read` returns `"A"` | `00 01 41` | None |

The test uses `faults.ReadWriter.ShortWrite` to send the first header
byte and return the error in the same call. Both writers report the
error. Only the fixed one keeps `01 41` for the retry.

## Catch the loss before the retry

The model encodes every accepted message independently. It predicts
how many bytes the endpoint accepted, then checks both sides of that
split after each operation. The wire must contain the expected prefix
and the queue must hold the remaining suffix.

That check catches the fault on the first flush. Here is the part of the
diagnostic that the replay test checks for the missing bytes.

```text
wire=00 pending=, want wire=00 pending=0141
```

For your own writer, account for `n` before handling `err`. Keeping
the whole frame would send the first byte twice. Dropping the whole
frame loses the suffix. The same check catches either mistake.

The endpoint runs in memory. The tape chooses faults before I/O starts,
so changing how many internal reads the parser makes leaves the next
operation's choices intact.

[See how a cache test shrinks a stale timer to three calls](../ttlcache/README.md).
