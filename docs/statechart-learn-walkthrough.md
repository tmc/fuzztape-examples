---
title: Learn a combination lock
description: Use Mealy L* to learn a statechart from a Go system. See which inputs expose a wrong prediction.
---

The lock opens on `a a b a`. A deliberately broken chart predicts
“closed” on the final key. Try the same four keys after correcting
that one output.

## Why the learner needs four states

The lock gives the same answer after `a`, `a a` and `a a b`.
Each time it says “closed.” What separates those states is what
opens the lock **next**.

| Keys so far | Keys to open |
| --- | --- |
| None | `a a b a` |
| `a` | `a b a` |
| `a a` | `b a` |
| `a a b` | `a` |

Opening is an output on the last key. The next key starts a new
attempt. The chart needs no fifth state for “open.”

## How the learner checks a guess

1. Give `statechart/learn` a fresh system for each sequence. Its
   `Step` method takes one key and returns the lock’s answer.
2. Mealy L* groups prefixes that give the same answers to the
   continuations it has tried.
3. `RunOracle` converts the guess to an `sc` chart. In a child test,
   `Machine.Run` drives the chart and lock with the same keys. It
   can start by replaying a prefix that reaches a particular state.
4. A disagreement gives the learner a sequence it can use to refine
   the chart. If the search budget runs out without a disagreement,
   review the candidate against independent examples.

In three rounds, `TestLearnLock` found four states.
The control `TestOracleSeesFlippedOutput` changed the final answer on purpose.
The checker returned `[a a b a]`, the sequence above.

## What a passing chart can miss

In `TestCalcControl`, an 11-state chart agreed with a simplified
calculator on all 2,000 held-out sequences. The checker caught all
four deliberate changes and accepted the unchanged control.

Then the test used the **real calculator** with the same observation
function. Only **967 of 2,000** sequences agreed. An arithmetic
result can change what the next key does. If two displays look
identical to the learner but only one represents zero, expose that
distinction and test again.

## Reproduce the local experiment

These tests use the prototype `statechart` module in the Fuzztape
checkout at `45023fb2` and `sc` at `f83c2841`. They require local
code from the unreleased v0.6.0 work. The published v0.5.0 module
alone cannot run them.

From the prototype’s `statechart` directory, set `SC_ROOT` to the
absolute path of the matching `sc` checkout. Check that the module’s
local `replace` directives point to that checkout and the parent
Fuzztape directory.

```sh
export GOWORK=off
bin=$(mktemp -d)
go -C "${SC_ROOT:?set SC_ROOT}" build -o "$bin/sc" ./cmd/sc
SC="$bin/sc" go test -v -count=1 ./learn \
  -run '^(TestLearnLock|TestOracleSeesFlippedOutput|TestCalcCommaGuidance|TestCalcControl)$'
```

The test `TestCalcCommaGuidance` compares two searches on a formatting
task. At seed 1 both found nine states. Feature guidance took four
rounds and 32,913 oracle steps. The unguided search took five rounds
and 37,782 steps. This comparison covers one seed.

Next, [recover a list’s keyboard rules](bubbles-list-recovery.md)
when two parts of the interface change independently.
