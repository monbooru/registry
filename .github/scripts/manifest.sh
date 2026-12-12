#!/bin/sh
set -eu

files=$(find plugins taggers -type f 2>/dev/null | LC_ALL=C sort | while read -r f; do
  printf '%s\t%s\n' "$f" "$(sha256sum "$f" | cut -d' ' -f1)"
done | jq -R -s 'split("\n") | map(select(. != "") | split("\t") | {(.[0]): .[1]}) | add // {}')
withdrawn=$(jq '[.withdrawn[]? | {kind, name}]' registry.json)
jq -n -S --argjson files "$files" --argjson withdrawn "$withdrawn" --arg at "${AT:-$(date -u +%Y-%m-%dT%H:%M:%SZ)}" \
  '{format: 1, at: $at, files: $files, withdrawn: $withdrawn}'
