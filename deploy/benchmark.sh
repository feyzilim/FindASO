#!/bin/sh
# Usage: sh deploy/benchmark.sh RELEASE [REPORT_DIRECTORY]
# FINDASO_BENCHMARK_SOURCE can point at a trusted older source tree.
set -eu
umask 077
case ${1:-} in
    ''|*[!a-zA-Z0-9._-]*) echo "usage: $0 RELEASE [REPORT_DIRECTORY]" >&2; exit 2 ;;
esac
root=$(CDPATH= cd "$(dirname "$0")/.." && pwd)
source_dir=${FINDASO_BENCHMARK_SOURCE:-${OPENASO_BENCHMARK_SOURCE:-$root}}
dir=${2:-"$root/reports/benchmarks"}
mkdir -p "$dir"
dir=$(CDPATH= cd "$dir" && pwd)
work=$(mktemp -d "$dir/.measure.XXXXXXXX")
trap 'rm -f "$work"/probe.go "$work"/overlay.json "$work"/previous.json "$work"/report.json "$work"/summary.md; rmdir "$work"' EXIT
prior=
for file in "$dir"/benchmark-*.json; do
    [ -f "$file" ] || continue
    if [ -z "$prior" ] || [ "$file" -nt "$prior" ]; then prior=$file; fi
done
if [ -n "$prior" ]; then cp "$prior" "$work/previous.json"; fi

# Use the same fixture on snapshots predating the benchmark. Never edit the snapshot.
fixture="$root/internal/search/release_benchmark_test.go"
if grep -Eq '^module[[:space:]]+openaso[[:space:]]*$' "$source_dir/go.mod"; then
    sed 's|"findaso/internal/|"openaso/internal/|g' "$fixture" > "$work/probe.go"
else
    cp "$fixture" "$work/probe.go"
fi
echo '{"Replace":{"/src/internal/search/release_benchmark_test.go":"/benchmark/probe.go"}}' > "$work/overlay.json"
docker compose -f "$source_dir/compose.test.yaml" run --rm -e GOPROXY=off \
    -e "FINDASO_BENCHMARK=$1" -v "$work:/benchmark" test \
    go test -count=1 -overlay=/benchmark/overlay.json -run '^TestReleaseBenchmark$' ./internal/search
test -s "$work/report.json"
test -s "$work/summary.md"
base="$dir/benchmark-$(date -u +%Y%m%dT%H%M%SZ)-$1"
ln "$work/summary.md" "$base.md"
ln "$work/report.json" "$base.json"
cat "$base.md"
echo "$base.json"
