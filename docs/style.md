---
title: Writing an example
description: House style and local checks for contributors to the Fuzztape examples.
---

## Voice

- **SHOULD** Give a newcomer a concrete failure and the shortest path to run it.
- **SHOULD** Start an example with the contract, a command from the root, a short transcript and its meaning. End with a related example.
- **SHOULD** Give reference readers the declaration, default and boundary. Separate the candidate from released versions.

## Notation

- **SHOULD** Write Fuzztape in prose. Use `fuzztape` for the import, `Machine.Run` for a method, `-fuzztape.seed` for a flag and `go.mod` for a path.
- **SHOULD** Put shell input in a `sh` fence without prompts. Label output `text` and mark excerpts. Aim for 80 columns.
- **MUST** Include a frontmatter description and avoid em dashes in new prose. Keep fenced lines within 112 columns at four-column tab stops. The `desc`, `dash` and `wide` checks enforce these rules.
- **MUST** Use a single leading hyphen for Fuzztape flags in prose. The `forbid` check enforces this spelling.

## Local checks

Run from the repository root. Replace `HEAD` with the review base for committed changes.
The Mintlify check needs `mint` on the path. It maps README pages to index
pages in a disposable copy because Mintlify skips README files.

```sh
scripts/style-gates.sh -since HEAD -width 112 -tabwidth 4 -forbid docs/style-forbid.txt .
mdvet .
md2html -nav -llms -vet -css docs/assets/brand/punch-print.css -html "$(mktemp -d)"
scripts/check-mint.sh
```
