---
title: "Evidence: c-libfuzzer"
description: Measured MC/DC, branch, line, and region coverage of c/parser.c comparing hand-written seeds against libFuzzer-generated corpora.
---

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

Measured with Homebrew clang version 22.1.8, `arm64-apple-darwin25.6.0`,
fuzztape v0.3.0:

| corpus | MC/DC conditions | branches | lines | regions |
| --- | --- | --- | --- | --- |
| `testdata/seeds` (4 hand-written, extracted) | 1/4 — 25.00% | 80.77% | 87.88% | 89.19% |
| + 25s of libFuzzer (96–101 inputs, 3 earlier runs) | 4/4 — 100.00% | 96.15% | 96.97% | 97.30% |
| + 25s of libFuzzer (92 files, clean rebuild) | 4/4 — 100.00% | 100.00% | 100.00% | 100.00% |

Reproduce:

```sh
make mcdc                                     # extracted seeds
make all && mkdir -p build/corpus && cp build/seeds/* build/corpus/
build/fuzz-parser -max_total_time=25 build/corpus
make mcdc CORPUS=build/corpus                 # after fuzzing
```

Both decisions in `c/parser.c` are multi-condition —
`version != 1 && version != 2` (line 24) and
`version == 2 && (b & 0xf0) == 0xa0` (line 42). The seeds show one
independence pair, line 42's `C1-Pair: covered: (1,2)`; line 24's
pairs and line 42's C2 read `not covered`. After fuzzing,
`llvm-cov show -show-mcdc` reports every pair covered
(`C1-Pair: covered: (1,3)`, `C2-Pair: covered: (2,3)` for both).

The seeds reach 80.77% of branches but 25% of MC/DC conditions. That
gap is the point: branch coverage is satisfied by executing a decision
both ways, MC/DC is not, and a seed corpus written by hand tends to
satisfy the first and miss the second. The seeds were written to
exercise operations (see `TestSeeds`), not conditions, and fuzzing
closes the gap without anyone writing a test per condition.

The three earlier fuzz runs missed line 38, which rejects a zero
payload byte when flag bit 0 forbids one. The clean rebuild's fuzz
run retained an input that executed that line and closed the branch
gap. Corpus contents and source coverage can vary across runs.

Scope: these numbers are for `c/parser.c` only, under this driver. Go
coverage instrumentation does not measure C branches, so nothing here
is derived from the Go harness.
