#!/usr/bin/env bash
# Download the Tag Manager API v1 and v2 discovery documents into <dir> in
# normalized form (see internal/discovery/normalize.go). Google serves the
# documents with a different key order on each request; normalizing them makes
# the output identical whenever the API content is identical.
#
# Usage: scripts/fetch-discovery.sh <dir>
set -euo pipefail

out="$1"
repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

(cd "${repo_root}" && go build -o "${work}/normalize" ./internal/discovery/cmd/normalize)

for version in v1 v2; do
  curl -fsSL "https://tagmanager.googleapis.com/\$discovery/rest?version=${version}" -o "${work}/${version}.raw.json"
  "${work}/normalize" < "${work}/${version}.raw.json" > "${work}/${version}.json"
done

mkdir -p "${out}"
for version in v1 v2; do
  mv "${work}/${version}.json" "${out}/${version}.json"
done
