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
The interactive site uses md2html. Mintlify checks the static guides
and links without the playback controls or navigation filter.
The Mintlify check needs `mint` on the path. It maps README pages to index
pages in a disposable copy because Mintlify skips README files.

```sh
scripts/style-gates.sh -since HEAD -width 112 -tabwidth 4 -forbid docs/style-forbid.txt .
sh scripts/check-samples.sh
site=$(mktemp -d)
sh scripts/build-site.sh "$site"
node scripts/check-links.mjs "$site"
DOCS_BASE="file://$site" node scripts/check-render.mjs
scripts/check-mint.sh
```

Use Node 22 or newer. Set `CHROME` to the browser executable if Brave
isn't installed in the standard macOS location. Use a fresh output directory
outside the source tree. The build adds the guide filter and recorded
walkthroughs after rendering. Set `CI=true` to download the public module
into an empty cache. Set `FUZZTAPE_CORE` to a local candidate checkout to
exercise both versions. The sample checks use Bash and `jq`.
