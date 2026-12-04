#!/usr/bin/env bash
# Summarize changes between two Tag Manager API discovery documents as
# Markdown: revision, added and removed methods, schemas and schema fields.
#
# Usage: scripts/discovery-diff.sh <embedded.json> <latest.json>
set -euo pipefail

old="$1"
new="$2"

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

list() {
  jq -r '
    ([.. | objects | select(has("httpMethod") and has("id")) | "method \(.id)"]),
    ([.schemas | to_entries[] | "schema \(.key)"]),
    ([.schemas | to_entries[] | .key as $schema | (.value.properties // {}) | keys[] | "field \($schema).\(.)"])
    | .[]' "$1" | sort -u
}

list "$old" > "$work/old"
list "$new" > "$work/new"

echo "### $(jq -r '.version' "$new"): revision $(jq -r '.revision' "$old") → $(jq -r '.revision' "$new")"
echo
added="$(comm -13 "$work/old" "$work/new")"
removed="$(comm -23 "$work/old" "$work/new")"
if [ -z "$added" ] && [ -z "$removed" ]; then
  echo "No methods, schemas or fields were added or removed. Only descriptions, enums or other details changed."
  echo
  exit 0
fi
if [ -n "$added" ]; then
  echo "Added:"
  echo
  printf '%s\n' "$added" | sed 's/^/- /'
  echo
fi
if [ -n "$removed" ]; then
  echo "Removed:"
  echo
  printf '%s\n' "$removed" | sed 's/^/- /'
  echo
fi
