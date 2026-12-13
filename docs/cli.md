---
title: Test flags and CLI
description: Repeat a search, replay a saved case or list fuzz targets in a local v0.6.0 candidate checkout.
---

These commands require the [candidate setup](quickstart.md#use-the-examples-checkout).
For the public v0.4.0 release, follow the [first test](quickstart.md)
and [replay its corpus in CI](ci.md).

## Test flags

Place the package before custom flags, as in
`go test -count=1 -v ./walstore -run '^TestStore$' -fuzztape.seed=1`.

| Flag | Effect |
| --- | --- |
| `-fuzztape.seed=1` or `-fuzztape.seed=name` | Repeat a search using an integer or a seed derived from the test name. |
| `-fuzztape.replay` | Supply a token for one test. |
| `-fuzztape.report` | Append JSONL records. For mixed packages, set `FUZZTAPE_REPORT` to an absolute path. |
| `-fuzztape.shrink=bytes` | Use byte shrinking. |
| `-fuzztape.subtests` | Expose individual random cases as subtests. |
| `-fuzztape.failures=all` | Continue after distinct failures where supported. Bubble and fail-fast runs stop early. |

## Command line

From a module using the candidate, run `go run github.com/tmc/fuzztape/cmd/fuzztape list`.
Replace `list` with a command below. Discovery respects build constraints
and skips nested modules.

| Command | Purpose |
| --- | --- |
| `list` | Print package and target pairs. |
| `matrix` | Emit a JSON matrix for CI. |
| `run -time 60s` | Budget one minute per target. |
| `test ./...` | Run Go tests with the command's toolchain overlays. |
| `overlay dir` | Write overlay files to a directory. |
| `covgen` | Generate a Go coverage table for a foreign build. |
