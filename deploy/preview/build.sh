#!/usr/bin/env bash
# Usage: deploy/preview/build.sh [output-directory [os-arch ...]]
# Build in a fresh staging directory before switching the server's tool root.
set -euo pipefail
umask 022
cd "$(dirname "$0")/../.."
out=${1:-bin/preview}
if (($#)); then shift; fi
if (($# == 0)); then
    set -- darwin-arm64 darwin-amd64 linux-arm64 linux-amd64 windows-arm64 windows-amd64
fi

targets=("$@")
for target in "${targets[@]}"; do
    case "$target" in
        darwin-arm64|darwin-amd64|linux-arm64|linux-amd64|windows-arm64|windows-amd64) ;;
        *) echo "Unsupported target: $target" >&2; exit 2 ;;
    esac
done

output_path() {
    case "$1" in
        windows-*) printf '%s/%s/orbipin-preview.exe' "$out" "$1" ;;
        *) printf '%s/%s/orbipin-preview' "$out" "$1" ;;
    esac
}

build_target() {
    local target=$1
    local file
    file=$(output_path "$target")
    mkdir -p "$out/$target"
    GOOS="${target%-*}" GOARCH="${target#*-}" CGO_ENABLED=0 go build \
        -buildvcs=false -trimpath -tags orbipin_check -ldflags='-s -w' \
        -o "$file" ./server/cmd/orbipin-check
    chmod 755 "$file"
}

jobs=${ORBIPIN_BUILD_JOBS:-4}
if ! [[ "$jobs" =~ ^[1-9][0-9]*$ ]]; then
    echo "Invalid ORBIPIN_BUILD_JOBS: $jobs" >&2
    exit 2
fi

if ((${#targets[@]} > 1)); then
    go mod download
fi

pids=()
failed=0
for target in "${targets[@]}"; do
    while ((${#pids[@]} >= jobs)); do
        next=()
        for pid in "${pids[@]}"; do
            if kill -0 "$pid" 2>/dev/null; then
                next+=("$pid")
            elif ! wait "$pid"; then
                failed=1
            fi
        done
        pids=(${next[@]+"${next[@]}"})
        ((${#pids[@]} >= jobs)) && sleep 0.2
    done
    build_target "$target" &
    pids+=($!)
done

for pid in "${pids[@]}"; do
    if ! wait "$pid"; then
        failed=1
    fi
done
((failed == 0))

for target in "${targets[@]}"; do
    file=$(output_path "$target")
    if command -v sha256sum >/dev/null; then
        sha256sum "$file"
    else
        shasum -a 256 "$file"
    fi
done
