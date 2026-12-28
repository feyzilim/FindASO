#!/usr/bin/env bash
# Run on the host. Only the short-lived access token crosses into the CLI,
# over stdin. The app service never needs a key or an OAuth client secret.
set +x
set -euo pipefail
cd "$(dirname "$0")/.."
account=${ASC_ADS_AD_ACCOUNT_ID:-}
if [[ ! "$account" =~ ^[1-9][0-9]*$ ]]; then
  echo 'Set ASC_ADS_AD_ACCOUNT_ID to the chosen v1 ad account ID.' >&2
  exit 2
fi
# Check the complete report query before asking asc for a token. This also
# rejects an extra --account flag overriding the explicitly selected one.
docker compose exec -T app /findaso ads preview "$@" >/dev/null
profile=()
if [[ -n "${ASC_ADS_PROFILE:-}" ]]; then
  profile=(--ads-profile "$ASC_ADS_PROFILE")
fi
asc ads auth token --confirm --output text ${profile[@]+"${profile[@]}"} |
  docker compose exec -T app /findaso ads popularity --account "$account" "$@"
