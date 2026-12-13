---
title: Test flags and CLI
description: Repeat a search, replay a saved case or list fuzz targets on Fuzztape v0.5.0.
---

Run these commands from the [examples root](quickstart.md#use-the-examples-checkout)
with Fuzztape v0.5.0.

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

Run `go run github.com/tmc/fuzztape/cmd/fuzztape list`.
Replace `list` with a command below. Discovery respects build constraints
and skips nested modules.

| Command | Purpose |
| --- | --- |
| `list` | Print package and target pairs. |
| `matrix` | Emit a JSON matrix for CI. |
| `run -time 60s` | Budget one minute per target. |
| `test ./...` | Run Go tests with the command's toolchain overlays. |

The [v0.6.0 preview](api-reference.md) also describes `overlay` and
`covgen`. The v0.5.0 command does not include those subcommands.
