"""Export only screenshots from the unsigned-in public example journey."""
import json
from pathlib import Path
import re
import struct
import sys

SIZES = {"iphone": {(1179, 2556), (1206, 2622)}, "ipad": {(2048, 2732), (2064, 2752)}}
LOCALES = {"en": "en-US", "zh-Hans": "zh-Hans"}


def export(folder, out, device):
    paths = set()
    for case in json.loads((folder / "manifest.json").read_text()):
        for attachment in case["attachments"]:
            name = attachment.get("suggestedHumanReadableName", "")
            match = re.match(r"^(en|zh-Hans)-(01-examples|02-preview)(?:[_. -]|$)", name)
            if not match:
                continue
            source = (folder / attachment["exportedFileName"]).resolve()
            if source.parent != folder.resolve():
                raise ValueError("Unexpected attachment path")
            data = source.read_bytes()
            if data[:8] != b"\x89PNG\r\n\x1a\n" or struct.unpack(">II", data[16:24]) not in SIZES[device]:
                raise ValueError("Unexpected screenshot format or resolution")
            target = out / LOCALES[match[1]] / device / (match[2] + ".png")
            if target in paths:
                raise ValueError("Duplicate screenshot")
            target.parent.mkdir(parents=True, exist_ok=True)
            with target.open("xb") as f:
                f.write(data)
            paths.add(target)
            print(target)
    if len(paths) != len(LOCALES) * 2:
        raise ValueError("Incomplete capture. Inspect the test results before using any files.")


if __name__ == "__main__":
    export(Path(sys.argv[1]), Path(sys.argv[2]), sys.argv[3])
