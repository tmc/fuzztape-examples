---
title: Check HTTP responses and state
description: "The notes service must return a response consistent with its stored notes."
---

The notes service must return a response consistent with its stored notes. The `httpapi` test uses `Machine.Check`.

## Run the test

From the [examples root](../docs/quickstart.md#use-the-examples-checkout), run the following command.

```sh
go test -count=1 -v ./httpapi -run '^TestHTTPAPI$'
```

Output excerpt from Go 1.26.3 on macOS arm64.

```text
--- PASS: TestHTTPAPI (0.24s)
```

Check the server snapshot after each response. A correct status alone cannot establish the final state.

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

Operations run sequentially against an in-memory `Server` over loopback TCP
(`httptest.Server`). This example exercises HTTP routing, JSON decoding, bearer
authentication, and ownership checks; it does not test concurrent HTTP clients,
TLS, or persistent storage.

[Next, retry a counter request](../netframe/README.md)
