#!/bin/bash
# Temporary Go overlay keeps the synthetic client out of the production binary.
set -euo pipefail
cd "$(dirname "$0")/.."
source macos/dependencies.sh
toolchain
overlay=$(mktemp -d "$cache/workload.XXXXXXXX")
trap 'rm -rf -- "$overlay"' EXIT
gofmt <macos/workload.go.in >"$overlay/workload_test.go"
python3 - "$overlay" <<'PY'
import json,sys
from pathlib import Path
d=Path(sys.argv[1])
virtual=Path.cwd()/"cmd/findaso/workload_darwin_test.go"
(d/"overlay.json").write_text(json.dumps({"Replace":{str(virtual):str(d/"workload_test.go")}}))
PY
FINDASO_TEST_MAC_BIN="$PWD/dist/macos/FindASO.app/Contents/MacOS" go test -overlay="$overlay/overlay.json" -count=1 -v ./cmd/findaso -run '^TestMacWorkload$'
