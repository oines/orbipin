#!/usr/bin/python3 -I
"""Stream a fixed release to a forced SSH command. No client-selected paths."""

import fcntl
import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.request

# Version marker exceeds the v1 length limit so a mismatched old receiver
# rejects a new bundle before switching. No archive or sender-supplied path.
MAGIC = b"OPR2"
PLATFORMS = ("darwin-arm64", "darwin-amd64", "linux-arm64", "linux-amd64", "windows-arm64", "windows-amd64")
PREVIEW = tuple(
    f"preview/{p}/orbipin-preview" + (".exe" if p.startswith("windows-") else "") for p in PLATFORMS
)
FILES = ("orbipin", "orbipin-sandboxd", "rootfs/runner", "config.json", "orbipin-stats", *PREVIEW)
BASE = Path("/opt/orbipin")
CURRENT = BASE / "current"
RELEASES = BASE / "releases"


def send(folder):
    sys.stdout.buffer.write(MAGIC)
    for name in FILES:
        data = (folder / name).read_bytes()
        sys.stdout.buffer.write(len(data).to_bytes(4, "big"))
        sys.stdout.buffer.write(hashlib.sha256(data).digest())
        sys.stdout.buffer.write(data)


def receive(folder):
    stream = sys.stdin.buffer
    if stream.read(len(MAGIC)) != MAGIC:
        raise ValueError("unexpected release format")
    for subdir in ("rootfs", "preview", *(f"preview/{p}" for p in PLATFORMS)):
        (folder / subdir).mkdir(mode=0o755)
    for name in FILES:
        size = int.from_bytes(stream.read(4), "big")
        expected = stream.read(32)
        if not 0 < size <= (65536 if name == "config.json" else (40 if name in PREVIEW else 64) << 20):
            raise ValueError("invalid release size")
        data = stream.read(size)
        if len(data) != size or hashlib.sha256(data).digest() != expected:
            raise ValueError("incomplete release")
        target = folder / name
        target.write_bytes(data)
        target.chmod(0o644 if name == "config.json" or name in PREVIEW else 0o755)
    if stream.read(1):
        raise ValueError("unexpected trailing data")
    folder.chmod(0o755)


def systemctl(*args):
    subprocess.run(["/usr/bin/systemctl", *args], check=True, timeout=40)


def ready(status, body):
    try:
        data = json.loads(body)
    except (ValueError, TypeError):
        return False
    if status == 200 and data.get("ok") is True:
        return True
    # Allow a pre-existing queue backlog during deploy; fail on DB, scheduler or sandbox.
    return status == 503 and data.get("failed") == ["queue"]


def switch(folder):
    tmp = BASE / ".new"
    tmp.unlink(missing_ok=True)
    tmp.symlink_to(folder)
    tmp.replace(CURRENT)
    # Submit both jobs together. The API's After=orbipin-sandbox.service
    # stops the scheduler first and starts the new sandbox before the API.
    systemctl("restart", "orbipin.service", "orbipin-sandbox.service")
    deadline = time.monotonic() + 30
    while time.monotonic() < deadline:
        time.sleep(1)
        try:
            with urllib.request.urlopen("http://127.0.0.1:8787/readyz", timeout=10) as r:
                if ready(r.status, r.read(2048)):
                    return
        except urllib.error.HTTPError as err:
            try:
                if ready(err.code, err.read(2048)):
                    return
            finally:
                err.close()
        except OSError:
            continue
    raise RuntimeError("release did not start")


def install():
    os.umask(0o022)
    with (BASE / ".deploy.lock").open("w") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX)
        previous = CURRENT.resolve() if CURRENT.is_symlink() else None
        release = Path(tempfile.mkdtemp(prefix="api-", dir=RELEASES))
        try:
            receive(release)
        except Exception:
            shutil.rmtree(release)
            raise
        try:
            switch(release)
        except Exception:
            if previous and (previous / "orbipin").is_file():
                switch(previous)
            raise
        for old in RELEASES.glob("api-*"):
            if old not in (previous, release) and old.is_dir() and not old.is_symlink():
                shutil.rmtree(old)
        print("OrbiPin healthy")


if __name__ == "__main__":
    if sys.argv[1:] == ["install"] and os.geteuid() == 0:
        install()
    elif len(sys.argv) == 3 and sys.argv[1] == "send":
        send(Path(sys.argv[2]))
    else:
        raise SystemExit("usage: release.py send <release-dir> | ssh <deploy-host>")
