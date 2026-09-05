# Evidence ledger

## MC/DC of parser.c

DO-178B Level A asks for modified condition/decision coverage: every
condition in a decision shown to independently change that decision's
outcome. `make mcdc` measures it. Two flags are not optional and are
easy to omit: `-fcoverage-mcdc` at compile time, and
`-show-mcdc-summary` on `llvm-cov report`. Without the second,
`llvm-cov report` prints Regions / Functions / Lines / Branches and no
MC/DC column at all, and a branch number read as an MC/DC number
overstates the result.

Measured on 2026-09-05, Homebrew clang version 22.1.8,
arm64-apple-darwin25.6.0.

| corpus | MC/DC conditions | branches | lines | regions |
| --- | --- | --- | --- | --- |
| `testdata/seeds` (3 hand-written) | 0/4 — 0.00% | 42.31% | 70.97% | 64.86% |
| + 25s of libFuzzer (109 inputs) | 4/4 — 100.00% | 100% | 100% | 100% |

Reproduce:

    make mcdc                                     # the seeds
    make all && build/fuzz-parser -max_total_time=25 <corpus-dir>
    make mcdc CORPUS=<corpus-dir>                 # after fuzzing

Both decisions in parser.c are multi-condition —
`version != 1 && version != 2` and
`version == 2 && (b & 0xf0) == 0xa0` — and both go 0.00% to 100.00%.
`llvm-cov show --show-mcdc` names the independence pairs it found
(`C1-Pair: covered: (1,3)`, `C2-Pair: covered: (2,3)`); before
fuzzing both read `not covered`.

The seeds reach 42.31% of branches while proving nothing about any
condition's independent effect. That gap is the point: branch coverage
is satisfied by executing a decision both ways, MC/DC is not, and a
seed corpus written by hand tends to satisfy the first and miss the
second. Fuzzing closes it here without anyone writing a test per
condition.

Scope: these numbers are for `parser.c` only, under this driver. Go
coverage instrumentation does not measure C branches, so nothing here
is derived from the Go harness.
