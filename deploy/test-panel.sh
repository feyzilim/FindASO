#!/bin/sh
# Uses a disposable DB and a mock Apple client. No workers contact the network.
set -eu
cd "$(dirname "$0")/.."
npm --prefix web run build
docker compose -f compose.test.yaml run --rm -p 127.0.0.1:8098:8098 \
  -v "$PWD/web/dist:/panel:ro" test go test -v -tags browser -count=1 -run '^TestPanelBrowser$' ./internal/httpapi &
server=$!
trap 'kill "$server" 2>/dev/null || true' EXIT
n=0
until curl -sfI http://127.0.0.1:8098/api/v1/status | grep -qi "^x-findaso-test: pgtest"; do
  n=$((n+1))
  if [ "$n" -ge 60 ] || ! kill -0 "$server" 2>/dev/null; then exit 1; fi
  sleep 1
done
npm --prefix web test
wait "$server"
trap - EXIT
