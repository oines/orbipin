#!/bin/bash
# Assemble the fixed production bundle. CI never uploads host admin scripts.
set -euo pipefail
cd "$(dirname "$0")/.."
out=${1:-bin/release}
export GOARCH=amd64 GOOS=linux CGO_ENABLED=0
mkdir -p "$out/rootfs"
cp deploy/sandbox/config.json "$out/config.json"

go mod download

build() { go build -trimpath -ldflags='-s -w' -o "$out/$1" "./server/cmd/$2"; }

# Build linux/amd64 orbipin alongside the other five cross-compiled preview
# targets so each GOOS/GOARCH stdlib is compiled once without contention.
build orbipin orbipin &
pid_api=$!
ORBIPIN_BUILD_JOBS="${ORBIPIN_BUILD_JOBS:-3}" bash deploy/preview/build.sh "$out/preview" \
    darwin-arm64 darwin-amd64 linux-arm64 windows-arm64 windows-amd64 &
pid_preview=$!

failed=0
wait "$pid_api" || failed=1

# Reuse the warm linux/amd64 build cache for the remaining Linux binaries.
if ((failed == 0)); then
    build orbipin-stats orbipin-stats &
    p1=$!
    build orbipin-sandboxd orbipin-sandboxd &
    p2=$!
    build rootfs/runner orbipin-runner &
    p3=$!
    bash deploy/preview/build.sh "$out/preview" linux-amd64 &
    p4=$!
    for pid in "$p1" "$p2" "$p3" "$p4"; do
        wait "$pid" || failed=1
    done
fi

wait "$pid_preview" || failed=1
((failed == 0))
