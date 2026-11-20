# Evidence ledger

## MC/DC of c/parser.c

DO-178B Level A asks for modified condition/decision coverage: every
condition in a decision shown to independently change that decision's
outcome. `make mcdc` measures it. Two flags are not optional and are
easy to omit: `-fcoverage-mcdc` at compile time, and
`-show-mcdc-summary` on `llvm-cov report`. Without the second,
`llvm-cov report` prints Regions / Functions / Lines / Branches and no
MC/DC column at all, and a branch number read as an MC/DC number
overstates the result.

`testdata/seeds` holds Go fuzz corpus files (`go test fuzz v1` ASCII
envelopes). Passing that directory straight to libFuzzer feeds the ASCII
header bytes into the tape instead of the seed tapes. `make mcdc`
extracts the raw tape bytes into `build/seeds` via `corpus.ReadFile`
(`scripts/extract_seeds.go`) before invoking `build/mcdc -runs=0`.

Measured with Homebrew clang version 22.1.8, `arm64-apple-darwin25.6.0`:

| corpus | MC/DC conditions | branches | lines | regions |
| --- | --- | --- | --- | --- |
| `testdata/seeds` (3 hand-written, extracted) | 0/4 — 0.00% | 34.62% | 51.52% | 48.65% |
| + 25s of libFuzzer (95 inputs) | 4/4 — 100.00% | 100.00% | 100.00% | 100.00% |

Reproduce:

    make mcdc                                     # extracted seeds
    make all && mkdir -p corpus && cp build/seeds/* corpus/
    build/fuzz-parser -max_total_time=25 corpus
    make mcdc CORPUS=corpus                       # after fuzzing

Both decisions in `c/parser.c` are multi-condition —
`version != 1 && version != 2` (line 24) and
`version == 2 && (b & 0xf0) == 0xa0` (line 42) — and both go 0.00% to
100.00%. `llvm-cov show -show-mcdc` names the independence pairs it
found (`C1-Pair: covered: (1,3)`, `C2-Pair: covered: (2,3)`); before
fuzzing both read `not covered`.

The extracted seeds reach 34.62% of branches while proving nothing about
any condition's independent effect. That gap is the point: branch
coverage is satisfied by executing a decision both ways, MC/DC is not,
and a seed corpus written by hand tends to satisfy the first and miss
the second. Fuzzing closes it here without anyone writing a test per
condition.

Scope: these numbers are for `c/parser.c` only, under this driver. Go
coverage instrumentation does not measure C branches, so nothing here
is derived from the Go harness.
