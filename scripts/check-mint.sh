#!/bin/sh
# Mintlify ignores README.md. Build its input from the same pages and nav.
set -eu
cd "$(dirname "$0")/.."
site=$(mktemp -d)
trap 'rm -rf "$site"' EXIT
cp -R docs "$site"
sed 's|README"|index"|g' docs.json >"$site/docs.json"
for page in README.md */README.md docs/*.md docs/*/*.md */EVIDENCE.md */design/*.md; do
    mkdir -p "$site/$(dirname "$page")"
    dest=$(echo "$page" | sed 's/README\.md$/index.md/')
    sed -E 's|\]\(([-a-zA-Z0-9_./]*)README\.md([#)])|](\1index.md\2|g' "$page" >"$site/$dest"
done
rm "$site/docs/exp/README.md"
cd "$site"
mint validate
mint broken-links
