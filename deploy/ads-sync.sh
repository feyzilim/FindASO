#!/usr/bin/env bash
# Read a country/month through the normal archived, quota-aware CLI.
set +x
set -euo pipefail
cd "$(dirname "$0")/.."
if [[ $# != 2 || ! $1 =~ ^[A-Z]{2}$ || ! $2 =~ ^[0-9]{4}-(0[1-9]|1[0-2])$ ]]; then
  echo "Usage: bash deploy/ads-sync.sh BR 2026-11" >&2
  exit 2
fi
command -v jq >/dev/null
offset=0
total=-1
for ((page_number=0;page_number<100;page_number++)); do
  page=$(bash deploy/ads-popularity.sh --country "$1" --month "$2" --offset "$offset" --limit 5000 |
    jq -ce 'select(.state=="done" and (.row_count|type)=="number") | del(.rows)')
  echo "$page"
  count=$(jq -r '.row_count' <<<"$page")
  reported=$(jq -r '.total_count // -1' <<<"$page")
  if (( reported >= 0 )); then
    if (( total >= 0 && reported != total )); then echo 'Report total changed' >&2; exit 1; fi
    total=$reported
  fi
  offset=$((offset+count))
  if (( total == offset || (total < 0 && count == 0) )); then exit 0; fi
  if (( count == 0 || (total >= 0 && offset > total) )); then echo 'Incomplete page' >&2; exit 1; fi
done
echo 'Stopped after 100 pages' >&2
exit 1
