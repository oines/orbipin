#!/bin/bash
# Render local sample data with the same SwiftUI views used in OrbiPin.
# Pass the UDID of a booted iOS simulator and an output directory.
set -euo pipefail
if [[ $# != 2 ]]; then
    echo 'Usage: render.sh SIMULATOR_UDID OUTPUT_DIRECTORY' >&2
    exit 2
fi
here="$(cd "$(dirname "$0")" && pwd)"
root="$(cd "$here/../../../../.." && pwd)"
device="$1"
mkdir -p "$2"
output="$(cd "$2" && pwd)"
build="$(mktemp -d "${TMPDIR:-/tmp}/orbipin-art.XXXXXXXX")"
trap 'rm -rf "$build"' EXIT
cd "$root"
go run -tags orbipin_check ./server/cmd/orbipin-check "$here/widgets.json" >/dev/null
sdk="$(xcrun --sdk iphonesimulator --show-sdk-path)"
flags=(-sdk "$sdk" -target "$(uname -m)-apple-ios17.0-simulator"
       -parse-as-library -whole-module-optimization -D ORBIPIN_OFFLINE_RENDERER -I "$build")
# Use the same network-free core files as apple/Package.swift.
xcrun --sdk iphonesimulator swiftc "${flags[@]}" -module-name OrbiPinCore \
    -emit-module -emit-module-path "$build/OrbiPinCore.swiftmodule" -emit-object \
    apple/OrbiPinCore/Sources/{Cards,CompactLayout,JSONValue,Models,ServerDate,ViewCapabilities,ViewDocument}.swift \
    -o "$build/OrbiPinCore.o"
xcrun --sdk iphonesimulator swiftc "${flags[@]}" -module-name OrbiPinUI \
    -emit-module -emit-module-path "$build/OrbiPinUI.swiftmodule" -emit-object \
    apple/OrbiPinUI/Sources/*.swift -o "$build/OrbiPinUI.o"
xcrun --sdk iphonesimulator swiftc "${flags[@]}" -module-name StoreGraphics \
    apple/OrbiPinRender/Sources/Input.swift "$here/StoreArtwork.swift" \
    "$build/OrbiPinCore.o" "$build/OrbiPinUI.o" -o "$build/store-export"
xcrun simctl spawn "$device" "$build/store-export" "$here/widgets.json" "$output"

