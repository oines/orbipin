#!/usr/bin/env bash
# Build static downloads in a staging directory, independently of the hosted API.
set -euo pipefail
umask 022
if [[ $# != 1 || "$1" != /* || "$1" == / ]]; then
    echo "Usage: site/tools.sh /absolute/path/to/preview-cli" >&2
    exit 2
fi
cd "$(dirname "$0")/.."
bash deploy/preview/build.sh "$1"

python3 - "$1" <<'PY'
from hashlib import sha256
import json
from pathlib import Path
import subprocess
import sys

out = Path(sys.argv[1])
platforms = {}
dependencies = {}
for os in ("darwin", "linux", "windows"):
    for arch in ("arm64", "amd64"):
        platform = f"{os}-{arch}"
        name = "orbipin-preview.exe" if os == "windows" else "orbipin-preview"
        file = out / platform / name
        info = json.loads(subprocess.check_output(["go", "version", "-m", "-json", file]))
        dependencies.update((dep["Path"], dep["Version"]) for dep in info["Deps"])
        platforms[platform] = {
            "path": f"{platform}/{name}", "filename": name, "bytes": file.stat().st_size,
            "sha256": sha256(file.read_bytes()).hexdigest(), "png": True,
        }

# Use the actual binaries' dependency list so notices track go.mod upgrades.
goroot = Path(subprocess.check_output(["go", "env", "GOROOT"], text=True).strip())
go_license = goroot / "LICENSE"
if not go_license.exists():  # Homebrew places the license beside libexec.
    go_license = goroot.parent / "LICENSE"
notices = ["Go\n\n" + go_license.read_text(encoding="utf-8")]
modules = sorted(dependencies)
paths = subprocess.check_output(["go", "list", "-m", "-f", "{{.Path}}\t{{.Dir}}", *modules], text=True)
dirs = dict(line.split("\t", 1) for line in paths.splitlines())
for module in modules:
    directory = dirs[module]
    root = Path(directory)
    if not directory or not any((root / name).is_file() for name in ("LICENSE", "LICENSE.txt")):
        sys.exit(f"Missing license for {module}")
    for name in ("LICENSE", "LICENSE.txt", "NOTICE", "THIRD_PARTY_NOTICES", "PATENTS"):
        path = root / name
        if path.is_file():
            notices.append(f"{module} {dependencies[module]} · {name}\n\n" + path.read_text(encoding="utf-8"))
(out / "THIRD_PARTY_NOTICES.txt").write_text("\n\n".join(notices), encoding="utf-8")
(out / "OFL.txt").write_bytes(Path("server/internal/preview/fonts/OFL.txt").read_bytes())
manifest = {"platforms": platforms, "licenses": ["OFL.txt", "THIRD_PARTY_NOTICES.txt"]}
(out / "manifest.json").write_text(json.dumps(manifest, indent=2) + "\n", encoding="utf-8")
PY
