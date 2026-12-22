#!/usr/bin/env python3
"""Single-host monitoring. Only fixed health codes can enter alerts."""
import http.client
import json
import os
from pathlib import Path
import shutil
import subprocess
import time
import urllib.error
import urllib.parse
import urllib.request

PUBLIC = "https://orbipin.oines.dev/api/v1/health"
LOCAL = "http://127.0.0.1:8787/readyz"
UNITS = ("orbipin", "orbipin-sandbox", "postgresql@17-main", "caddy", "orbipin-tunnel")
OPTIONAL_FAILED_UNITS = (("orbipin-backup", "backup"), ("orbipin-backup-sync", "backup_sync"))
READY_CODES = {"scheduler", "database", "sandbox", "queue"}
CODES = READY_CODES | set(UNITS) | {code for _, code in OPTIONAL_FAILED_UNITS} | {"https", "readiness", "disk", "memory"}


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *args):
        return None


# Proxy variables and HTTP redirects must never divert a private webhook.
HTTP = urllib.request.build_opener(urllib.request.ProxyHandler({}), NoRedirect())
HTTP.addheaders = [("User-Agent", "OrbiPin-Monitor/1.0")]


def check_api(url):
    local = url == LOCAL
    generic = {"readiness" if local else "https"}
    try:
        try:
            response = HTTP.open(url, timeout=12 if local else 5)
        except urllib.error.HTTPError as error:
            response = error
        with response:
            if "no-store" not in response.headers.get("Cache-Control", ""):
                return generic
            body = json.loads(response.read(4096))
            if response.status == 200 and body.get("ok") is True:
                return set()
            if local and response.status == 503:
                return READY_CODES.intersection(body.get("failed", [])) or generic
            return generic
    except (OSError, ValueError, TypeError, AttributeError, http.client.HTTPException):
        return generic


def collect():
    failed = check_api(LOCAL) | check_api(PUBLIC)
    for unit in UNITS:
        try:
            subprocess.run(["systemctl", "is-active", "--quiet", unit],
                           check=True, timeout=3, stderr=subprocess.DEVNULL)
        except (OSError, subprocess.SubprocessError):
            failed.add(unit)
    for unit, code in OPTIONAL_FAILED_UNITS:
        try:
            result = subprocess.run(["systemctl", "is-failed", "--quiet", unit],
                                    timeout=3, stderr=subprocess.DEVNULL)
            if result.returncode == 0:
                failed.add(code)
        except (OSError, subprocess.SubprocessError):
            pass
    for path in ("/", "/var/lib/postgresql"):
        try:
            total, _, free = shutil.disk_usage(path)
            if free < max(1 << 30, total // 10):
                failed.add("disk")
        except OSError:
            failed.add("disk")
    meminfo = Path("/proc/meminfo").read_text().splitlines()
    available = next((int(x.split()[1]) for x in meminfo if x.startswith("MemAvailable:")), 0)
    if available < 64 * 1024:
        failed.add("memory")
    return failed


def update(state, failed, now):
    """Track each symptom independently. Never include a response or identifier."""
    changes = {"alert": [], "recovered": []}
    for code in sorted(CODES):
        if code not in failed:
            previous = state.get(code)
            if previous and previous.get("sent"):
                if not previous.get("clearing"):
                    previous["clearing"] = True
                    continue
                changes["recovered"].append(code)
            state.pop(code, None)
            continue
        incident = state.setdefault(code, {"count": 0})
        incident.pop("clearing", None)
        incident["count"] += 1
        if incident["count"] >= 3 and now >= incident.get("remind_at", 0):
            changes["alert"].append(code)
            incident["sent"] = True
            incident["remind_at"] = now + 6 * 3600
    return changes


def notify(event):
    directory = os.getenv("CREDENTIALS_DIRECTORY")
    if not directory:
        return
    path = Path(directory) / "monitor_webhook"
    if not path.is_file():
        return
    try:
        url = path.read_text().strip()
        parsed = urllib.parse.urlsplit(url)
        if parsed.scheme != "https" or not parsed.hostname or parsed.username is not None:
            raise ValueError("invalid endpoint")
        request = urllib.request.Request(url, data=json.dumps(event).encode(),
                                         headers={"Content-Type": "application/json"})
        with HTTP.open(request, timeout=5):
            pass
    except (OSError, ValueError, http.client.HTTPException):
        # Exceptions may include URLs with credentials.
        print("<3>OrbiPin monitor could not deliver webhook")


def main():
    directory = Path(os.environ["STATE_DIRECTORY"])
    path = directory / "status.json"
    state = json.loads(path.read_text()) if path.exists() else {}
    changes = update(state, collect(), int(time.time()))
    temporary = path.with_suffix(".tmp")
    temporary.write_text(json.dumps(state))
    temporary.replace(path)
    if changes["alert"] or changes["recovered"]:
        event = {"service": "orbipin", **changes}
        priority = "<3>" if changes["alert"] else "<6>"
        print(priority + json.dumps(event), flush=True)
        notify(event)


if __name__ == "__main__":
    main()
