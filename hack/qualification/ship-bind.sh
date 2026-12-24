#!/usr/bin/env bash
# Builds the CLI and the audit reader bound to a ship-build.sh output.
#
#   hack/qualification/ship-bind.sh OUT
#
# Writes OUT/tide, OUT/live-audit (bound to the source commit and the pinned
# manager digest), OUT/live-reader.json and OUT/binaries.sha256, and checks the
# reader's file bindings against OUT/source.
set -euo pipefail
[ $# = 1 ] || { echo "usage: $0 OUT" >&2; exit 2; }
OUT=$(cd "$1" && pwd)
REV=$(cat "$OUT/REV")
cd "$OUT/source"
P=github.com/jsquirrelz/tide/test/qualification/stagecpu/nativeaudit
IMG=$(python3 -c 'import json,sys;print(json.load(open(sys.argv[1]))["image"])' "$OUT/pins/manager.pin")
go build -buildvcs=false -ldflags='-s -w' -o "$OUT/tide" ./cmd/tide
F=$(python3 -B scripts/stage-cpu-comparison/isolated.py reader-flags)
go build -buildvcs=false -ldflags "$F -X $P.applicationSource=$REV -X $P.managerImage=$IMG" -o "$OUT/live-audit" ./cmd/tide-stage-audit
"$OUT/live-audit" --expected-source-binding > "$OUT/live-reader.json"
python3 - "$OUT" "$REV" "$IMG" <<'P'
import hashlib,json,pathlib,sys
s,rev,img=sys.argv[1:];b=json.loads((pathlib.Path(s)/'live-reader.json').read_text())
assert b['applicationSource']==rev and b['managerImage']==img
for p,d in b['files'].items():assert hashlib.sha256((pathlib.Path(s)/'source'/p).read_bytes()).hexdigest()==d,p
print('reader bound to',rev[:12],img[-12:],len(b['files']),'files')
P
shasum -a 256 "$OUT/tide" "$OUT/live-audit" | sed "s#$OUT/##" > "$OUT/binaries.sha256"
