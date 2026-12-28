#!/usr/bin/env bash
# Run on the host. Asks Apple Ads for the current popularity of chosen terms
# in one storefront. By default these are all watched terms of the country,
# which covers the terms the monthly report does not list.
# Pipe the Cookie header of your own signed-in app-ads.apple.com session on
# stdin. It crosses into the CLI over stdin only and is never stored.
#   pbpaste | bash deploy/ads-keywords.sh BR
#   pbpaste | bash deploy/ads-keywords.sh BR --term "terapia online" --term ansiedade
set +x
set -euo pipefail
cd "$(dirname "$0")/.."
app=${ASC_ADS_APP_ID:-}
if [[ ! "$app" =~ ^[1-9][0-9]*$ ]]; then
  echo 'Set ASC_ADS_APP_ID to the App Store ID of an app in your Apple Ads account.' >&2
  exit 2
fi
if [[ $# -lt 1 || ! $1 =~ ^[A-Z]{2}$ ]]; then
  echo 'Usage: pbpaste | bash deploy/ads-keywords.sh BR [--term TERM ... | --watched --max-age 168h --batches 5]' >&2
  exit 2
fi
if [[ -t 0 ]]; then
  echo 'Pipe the Cookie header on stdin, for example: pbpaste | bash deploy/ads-keywords.sh BR' >&2
  exit 2
fi
country=$1
shift
# Without explicit terms, ask for the watched terms of the country.
watched=(--watched)
for arg in "$@"; do
  if [[ $arg == --term || $arg == --term=* || $arg == --watched ]]; then watched=(); fi
done
set -- ${watched[@]+"${watched[@]}"} "$@"
docker compose exec -T app /findaso ads keywords --app "$app" --country "$country" "$@"
