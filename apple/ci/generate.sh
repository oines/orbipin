#!/bin/bash
# Test and archive with the same upstream universal binary, without a Homebrew source build.
set -euo pipefail
cd "$(dirname "$0")/.."
version=2.49.1
digest=85a9fc411a8d0c1679093b9cd56f6cc4d6b360758eb8a0819cc730e10730f63b
tool_dir=$(mktemp -d)
trap 'rm -rf "$tool_dir"' EXIT
curl -fsSL --proto '=https' --retry 2 --connect-timeout 15 --max-time 90 \
  -o "$tool_dir/xcodegen.zip" "https://github.com/yonaskolb/XcodeGen/releases/download/$version/xcodegen.zip"
(
  cd "$tool_dir"
  printf '%s  xcodegen.zip\n' "$digest" | shasum -a 256 --check
  unzip -q xcodegen.zip
)
"$tool_dir/xcodegen/bin/xcodegen" generate
