#!/bin/sh
# Builds the pages for https://osc508.github.io/go/ into _site.
set -eu
cd "$(dirname "$0")/.."
rm -rf _site
head=$(mktemp)
trap 'rm -f "$head"' EXIT
version=$(git describe --tags --exact-match 2>/dev/null || echo "(unreleased)")
sed "s/VERSION/$version/" docs/head.html > "$head"
go run go.abhg.dev/doc2go@v0.12.2 -embed -frontmatter "$head" \
  -home github.com/osc508/go -highlight classes: -out _site .
cp docs/docs.css _site/
