#!/usr/bin/env bash
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

"${repo_root}/scripts/fetch-discovery.sh" "${repo_root}/internal/discovery"

(
  cd "${repo_root}"
  shasum -a 256 internal/discovery/v1.json internal/discovery/v2.json > internal/discovery/SHA256SUMS
  go test ./internal/discovery ./internal/provider -run 'TestEmbeddedDocuments|TestEveryDiscoveryMethodIsCovered'
)
