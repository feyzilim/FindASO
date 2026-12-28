#!/bin/sh
# One entry point for the checks before review. Never contact the live stack.
set -eu
cd "$(dirname "$0")/.."
case ${1:-} in
    ''|*[!a-zA-Z0-9._-]*) echo "usage: $0 RELEASE" >&2; exit 2 ;;
esac
docker compose -f compose.test.yaml run --rm test
sh deploy/test-panel.sh
sh deploy/test-backup.sh
# Run alone so WAL and timing measurements exclude the test workers.
sh deploy/benchmark.sh "$1"
