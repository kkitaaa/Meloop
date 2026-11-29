#!/usr/bin/env bash
set -euo pipefail

script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "$script_dir"

threshold="${COVERAGE_THRESHOLD:-60}"
profile="$(mktemp)"
trap 'rm -f "$profile"' EXIT

go test ./... -coverprofile="$profile"

coverage="$(go tool cover -func="$profile" | awk '$1 == "total:" { gsub(/%/, "", $3); print $3 }')"
if [[ -z "$coverage" ]]; then
  echo "Could not read total coverage from go tool cover" >&2
  exit 1
fi

printf 'Total post-service coverage: %s%% (minimum: %s%%)\n' "$coverage" "$threshold"
if ! awk -v coverage="$coverage" -v threshold="$threshold" 'BEGIN { exit !(coverage + 0 >= threshold + 0) }'; then
  echo "Post-service coverage is below the required ${threshold}%" >&2
  exit 1
fi
