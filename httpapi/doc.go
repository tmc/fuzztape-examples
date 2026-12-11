// Package httpapi implements a small bearer-authenticated HTTP notes service
// and demonstrates stateful fuzzing of an HTTP API with fuzztape.
//
// Users create, list, fetch, and delete their own notes over JSON endpoints
// exposed by [Server.Handler]. The tests drive the server through
// [net/http/httptest.Server] with valid, anonymous, and forged credentials,
// compare every response and [Server.Snapshot] against an in-memory model,
// and include a canary that catches a missing ownership check on DELETE.
package httpapi
