#!/bin/sh
set -eu
site=${1:?usage: sh scripts/build-site.sh OUTPUT}
mdvet .
md2html -nav -llms -vet -css docs/assets/brand/punch-print.css -html "$site" .
node scripts/enhance-site.mjs "$site"
