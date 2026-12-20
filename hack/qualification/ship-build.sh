#!/usr/bin/env bash
# Builds the qualification shipping images for one commit.
#
#   hack/qualification/ship-build.sh REV OUT
#
# OUT (absolute, new or empty) receives source/ (a git archive of REV), the
# pinned archives pins/ROLE.oci.tar with pins/ROLE.pin, ship.json (each role's
# digest, input hash and the commit it was built from), plan.json, bake.json,
# bake.N.log and timings. Every role is built from OUT/source, except a role
# whose input hash (ship.py) matches a stored pin, which is reused unchanged.
# The roles that build run concurrently in one bake on a persistent builder,
# so BuildKit's layer cache and its Go, npm and pip cache mounts survive
# between builds; the cache is pruned to TIDE_SHIP_CACHE_MAX after each build.
#
# Environment:
#   TIDE_SHIP_BUILDER       builder name (default tide-speed-ship)
#   TIDE_SHIP_STATE         pin store (default ~/.cache/tide-ship)
#   TIDE_SHIP_FORCE         comma-separated roles to rebuild, or "all"
#   TIDE_SHIP_CACHE_MAX     builder cache bound (default 15GB)
#   TIDE_SHIP_MIN_FREE_GB   refuse to build below this much free host disk (default 30)
#   TIDE_SHIP_WAIT_LOCK     wait while this file exists (a timing-sensitive live pass)
#   TIDE_SHIP_DRIVER_OPTS   builder container options (default cpu-shares=256, a
#                           quarter of a kind node's weight, so a live pass that
#                           starts mid-build keeps the CPU it contends for)
set -euo pipefail
[ $# = 2 ] || { sed -n '2,24p' "$0" | sed 's/^# \{0,1\}//'; exit 2; }
HERE=$(cd "$(dirname "$0")" && pwd)
REPO=$(git -C "$HERE" rev-parse --show-toplevel)
REV=$(git -C "$REPO" rev-parse --verify "$1^{commit}")
OUT=$2
B=${TIDE_SHIP_BUILDER:-tide-speed-ship}
STATE=${TIDE_SHIP_STATE:-$HOME/.cache/tide-ship}
CACHE_MAX=${TIDE_SHIP_CACHE_MAX:-15GB}
MIN_FREE_GB=${TIDE_SHIP_MIN_FREE_GB:-30}
DRIVER_OPTS=${TIDE_SHIP_DRIVER_OPTS-cpu-shares=256}
case $OUT in /*) ;; *) echo "OUT must be absolute" >&2; exit 2 ;; esac
mkdir -p "$OUT"; [ -z "$(ls -A "$OUT")" ] || { echo "OUT is not empty: $OUT" >&2; exit 2; }
if [ -n "${TIDE_SHIP_WAIT_LOCK:-}" ]; then
  while [ -e "$TIDE_SHIP_WAIT_LOCK" ]; do echo "waiting: $TIDE_SHIP_WAIT_LOCK exists"; sleep 60; done
fi
DISK=/System/Volumes/Data; [ -d "$DISK" ] || DISK=/
FREE_GB=$(( $(df -Pk "$DISK" | awk 'NR==2 {print $4}') / 1048576 ))
[ "$FREE_GB" -ge "$MIN_FREE_GB" ] || { echo "only ${FREE_GB}GB free on $DISK (need $MIN_FREE_GB)" >&2; exit 1; }
T0=$(date +%s); LAST=$T0
step() { local now; now=$(date +%s); echo "$1 $((now - LAST))s" | tee -a "$OUT/timings"; LAST=$now; }

echo "$REV" > "$OUT/REV"
mkdir "$OUT/source" "$OUT/build"
git -C "$REPO" archive "$REV" | tar -x -C "$OUT/source"
step archive

TIDE_SHIP_STATE=$STATE python3 -B "$HERE/ship.py" plan "$OUT"
step plan

CONFIG_SHA=$( { cat "$HERE/buildkitd.toml"; echo "$DRIVER_OPTS"; } | shasum -a 256 | cut -c1-12)
STAMP=$STATE/builder-$B.config
if docker buildx inspect "$B" >/dev/null 2>&1 && [ "$(cat "$STAMP" 2>/dev/null)" != "$CONFIG_SHA" ]; then
  echo "builder $B config changed; recreating it with its cache kept"
  docker buildx rm --keep-state "$B"
fi
if ! docker buildx inspect "$B" >/dev/null 2>&1; then
  docker buildx create --name "$B" --driver docker-container ${DRIVER_OPTS:+--driver-opt "$DRIVER_OPTS"} \
    --buildkitd-config "$HERE/buildkitd.toml" --bootstrap >/dev/null
  mkdir -p "$STATE"; echo "$CONFIG_SHA" > "$STAMP"
fi
step builder

cd "$OUT"
python3 -B "$HERE/ship.py" bake "$OUT" > bake.json
if python3 -c 'import json,sys; sys.exit(not json.load(open("bake.json"))["target"])'; then
  TO=$(command -v timeout || command -v gtimeout || true)
  # One retry absorbs a transient registry or module-proxy failure; the layers
  # the first attempt finished are cached, so a real failure fails again fast.
  for attempt in 1 2; do
    if ${TO:+$TO 3600} docker buildx bake --builder "$B" -f bake.json --progress plain \
        --metadata-file bake-metadata.json > "bake.$attempt.log" 2>&1; then break; fi
    echo "bake attempt $attempt failed; see $OUT/bake.$attempt.log" >&2; tail -20 "bake.$attempt.log" >&2
    [ $attempt = 2 ] && exit 1
  done
fi
step bake

TIDE_SHIP_STATE=$STATE python3 -B "$HERE/ship.py" pin "$OUT"
rmdir build
step pin

docker buildx prune --builder "$B" --max-used-space "$CACHE_MAX" -f > prune.log 2>&1 || echo "cache prune failed; see $OUT/prune.log" >&2
echo "builder cache: $(docker buildx du --builder "$B" 2>/dev/null | awk '/^Total:/ {print $2}')"
step prune
echo "total $(( $(date +%s) - T0 ))s" | tee -a "$OUT/timings"
