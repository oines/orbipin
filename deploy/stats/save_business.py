"""Atomic, per-source merge of private daily business aggregates. No Apple credentials."""

import datetime as dt
import fcntl
import json
import os
from pathlib import Path
import re
import tempfile

# Also prepended to the isolated receiver program for --ssh-host.
if "GROUPS" not in globals():
    import sys
    sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "analytics"))
    from business_fields import GROUPS, valid_business


def check_numbers(metrics, allowlist, *, raw=False):
    if not isinstance(metrics, dict) or not metrics.keys() <= allowlist:
        raise ValueError("unrecognized aggregate")
    for k, n in metrics.items():
        if type(n) not in (int, float) or not abs(n) < 2**53 or (not raw and not valid_business(k, n)):
            raise ValueError("invalid aggregate value")


def save(directory, app_id, day, updates):
    today = dt.datetime.now(dt.timezone.utc).date()
    if not today - dt.timedelta(days=30) <= day < today:
        raise ValueError("expected one of the previous 30 complete UTC days")
    if not isinstance(updates, dict) or not updates or not updates.keys() <= GROUPS.keys() - {"stability"}:
        raise ValueError("invalid import group")
    for name, metrics in updates.items():
        check_numbers(metrics, set(GROUPS[name].split()))

    if not re.fullmatch(r"[1-9][0-9]{0,18}", app_id):
        raise ValueError("expected an App Apple Identifier")
    directory.mkdir(mode=0o700, exist_ok=True)
    if directory.is_symlink() or directory.stat().st_mode & 0o077:
        raise ValueError("choose a private directory with mode 0700")
    fd = os.open(directory, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW)
    try:
        fcntl.flock(fd, fcntl.LOCK_EX)
        # Bind a dedicated archive to one app. Never rotate an arbitrary output
        # folder or divide crashes from one app by sessions from another.
        marker = directory / ".app-id"
        if marker.is_symlink():
            raise ValueError("invalid app scope")
        if not marker.exists():
            if any(directory.iterdir()):
                raise ValueError("expected an empty archive directory")
            with marker.open("x") as handle:
                os.fchmod(handle.fileno(), 0o600)
                handle.write(app_id)
        elif not marker.is_file() or marker.stat().st_size > 19 or marker.read_text() != app_id:
            raise ValueError("archive belongs to a different app")
        report = directory / (day.isoformat() + ".json")
        merged = {}
        if report.is_symlink() or (report.exists() and (not report.is_file() or report.stat().st_size > 65536)):
            raise ValueError("invalid imported report")
        if report.exists():
            merged = json.loads(report.read_bytes())
            check_numbers(merged, set(" ".join(GROUPS.values()).split()))
        for name, metrics in updates.items():
            for key in GROUPS[name].split():
                merged.pop(key, None)
            merged.update(metrics)
        # Reports can arrive on different days. Only divide like-for-like dates.
        merged.pop("crashes_per_1k", None)
        if merged.get("sessions") and "crashes" in merged:
            merged["crashes_per_1k"] = 1000 * merged["crashes"] / merged["sessions"]
        check_numbers(merged, set(" ".join(GROUPS.values()).split()))
        payload = json.dumps(merged, sort_keys=True, allow_nan=False).encode()
        with tempfile.NamedTemporaryFile(dir=directory, delete=False) as f:
            tmp = Path(f.name)
            try:
                f.write(payload)
                f.flush()
                os.fsync(f.fileno())
                tmp.replace(report)
            finally:
                tmp.unlink(missing_ok=True)
        for old in directory.glob("????-??-??.json"):
            try:
                date = dt.date.fromisoformat(old.stem)
            except ValueError:
                continue
            if date < today - dt.timedelta(days=30) and old.is_file() and not old.is_symlink():
                old.unlink(missing_ok=True)
    finally:
        os.close(fd)
