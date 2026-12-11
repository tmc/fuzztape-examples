---
title: httpapi — HTTP API Auth & Ownership
description: "Bearer-authenticated HTTP notes service driven over httptest.Server with fuzztape, checking responses and server state against a reference model."
---

This example uses fuzztape to drive an HTTP notes service ([`Server`](https://github.com/tmc/fuzztape-examples/blob/main/httpapi/httpapi.go))
over `net/http/httptest.Server`. Each operation sends one real HTTP request from
`alice`, `bob`, an `anonymous` caller, or `mallory` with a forged bearer token,
including malformed and empty JSON payloads the server must reject.

## Endpoints

| Endpoint | Behavior |
| --- | --- |
| `POST /notes` | Create a note for the authenticated user; returns `201` with `{"id": n}`, or `400` on invalid or empty JSON `body`. |
| `GET /notes` | Return a sorted JSON array of note IDs owned by the authenticated user. |
| `GET /notes/{id}` | Return `{"body": "..."}` if the note exists and belongs to the caller; otherwise `404`. |
| `DELETE /notes/{id}` | Delete the note if it exists and belongs to the caller (`204`); otherwise `404`. |

Requests without a valid `Authorization: Bearer <token>` header must return
`401`.

## Ops and oracle

Each case starts a fresh `Server` behind `httptest.NewServer` and runs up to 12
operations:

- `create`: picks a caller and a candidate request body (`"hi"`, `"multi\nline ✓"`,
  empty body, truncated JSON, or non-JSON) and sends `POST /notes`.
- `get`: picks a caller and either an existing note ID or `99` and sends
  `GET /notes/{id}`.
- `delete`: picks a caller and an existing note ID or `99` and sends
  `DELETE /notes/{id}`.
- `list`: picks a caller and sends `GET /notes`.

Every operation checks the HTTP status code and decoded JSON response against
the in-memory `model` map. After every operation, `Check` calls
`Server.Snapshot` to verify that the server's store holds the exact set of
notes, owners, and bodies predicted by the model.

## Planted bug

When `ownerCheck` is disabled on `Server`, `DELETE /notes/{id}` omits the
`n.Owner != user` check, allowing one authenticated user to delete another
user's note.

`TestHTTPAPICanary` uses `internal/canarytest` to run `noteMachine(false)` in a
child process under a fresh `t.TempDir()` with `-fuzztape.seed=1`. `Machine.Run`
discovers the authorization bypass organically and shrinks it to the minimal
2-request sequence:

```text
mutant discovered and shrunk to 29 bytes: ops=["create" "delete"] requests=["POST /notes as bob -> 201" "DELETE /notes/1 as alice -> 204"] failure=DELETE /notes/1 as alice: got 204, want 404
```

`canarytest.CheckDual` replays the shrunk tape against both `noteMachine(true)`
(which must pass) and `noteMachine(false)` (which must fail in `PhaseApply` on
op 1).

## Run

From the repository root (`fuzztape v0.4.0`):

```sh
go test -race -count=1 ./httpapi
go test -count=1 ./httpapi -run '^TestHTTPAPICanary$' -v
go test ./httpapi -run '^$' -fuzz '^FuzzHTTPAPI$' -fuzztime=5s -parallel=1
```

## Limits

Operations run sequentially against an in-memory `Server` over loopback TCP
(`httptest.Server`). This example exercises HTTP routing, JSON decoding, bearer
authentication, and ownership checks; it does not test concurrent HTTP clients,
TLS, or persistent storage.
