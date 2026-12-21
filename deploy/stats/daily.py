#!/usr/bin/env python3
"""Save one operator-only aggregate per UTC day. Do not journal the report."""

import datetime
import json
import os
from pathlib import Path
import subprocess
import tempfile


def save(directory, data):
    window = json.loads(data)["window"]
    day = datetime.date.fromisoformat(window["from_utc"][:10])
    until = datetime.date.fromisoformat(window["until_utc"][:10])
    if until != day + datetime.timedelta(days=1):
        raise ValueError("expected a single UTC day")
    with tempfile.NamedTemporaryFile(dir=directory, delete=False) as temporary:
        temporary.write(data)
    temporary = Path(temporary.name)
    try:
        temporary.replace(directory / f"{day}.json")
    finally:
        temporary.unlink(missing_ok=True)

    # Late Apple imports use the same retention horizon. Never follow links.
    business = directory / "business"
    if business.is_dir() and not business.is_symlink() and (business / ".app-id").is_file():
        for old in business.glob("????-??-??.json"):
            try:
                expired = datetime.date.fromisoformat(old.stem) <= day - datetime.timedelta(days=30)
            except ValueError:
                continue
            if expired and old.is_file() and not old.is_symlink():
                old.unlink(missing_ok=True)
    # Match only report names. A restart on the same day replaces that day's file.
    for path in directory.glob("????-??-??.json"):
        try:
            date = datetime.date.fromisoformat(path.stem)
        except ValueError:
            continue
        if date <= day - datetime.timedelta(days=30):
            path.unlink()


if __name__ == "__main__":
    binary = "/opt/orbipin/current/orbipin-stats"
    if not Path(binary).is_file():
        binary = "/usr/local/bin/orbipin-stats"  # Pre-bundle rollback
    data = subprocess.check_output(
        ["/usr/sbin/runuser", "-u", "orbipin", "--", binary, "-yesterday"], timeout=55
    )
    save(Path(os.environ["STATE_DIRECTORY"]), data)
