#!/usr/bin/env python3
"""Upload already-encrypted nightly backups to an S3-compatible bucket (PUT only)."""

from datetime import datetime, timezone
import hashlib
import hmac
import http.client
import json
import os
from pathlib import Path
import re
import ssl
import urllib.parse

BACKUP_DIR = Path("/var/backups/orbipin")
SNAPSHOT = re.compile(r"^orbipin-\d{4}-\d{2}-\d{2}\.dump\.age$")
BUCKET = re.compile(r"^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$")
REGION = re.compile(r"^[a-z0-9-]{1,32}$")
PREFIX = re.compile(r"^[A-Za-z0-9/_-]{0,128}$")
MAX_SIZE = 2 << 30
CHUNK_SIZE = 1 << 20


def credential(directory, name, *, required=True, default=""):
    path = Path(directory) / f"sync_{name}"
    if not path.is_file():
        if required:
            raise SystemExit(f"Missing backup sync credential: {name}")
        return default
    value = path.read_text(encoding="utf-8").strip()
    if required and not value:
        raise SystemExit(f"Empty backup sync credential: {name}")
    return value or default


def load_config(directory):
    endpoint = credential(directory, "endpoint")
    parsed = urllib.parse.urlsplit(endpoint)
    if (parsed.scheme != "https" or not parsed.hostname or parsed.username is not None
            or parsed.password is not None or parsed.query or parsed.fragment):
        raise SystemExit("Backup sync endpoint must be a plain HTTPS URL")
    base_path = parsed.path.rstrip("/")
    bucket = credential(directory, "bucket")
    if not BUCKET.fullmatch(bucket):
        raise SystemExit("Invalid backup sync bucket name")
    region = credential(directory, "region", required=False, default="auto")
    if not REGION.fullmatch(region):
        raise SystemExit("Invalid backup sync region")
    prefix = credential(directory, "prefix", required=False, default="orbipin").strip("/")
    if not PREFIX.fullmatch(prefix) or ".." in prefix.split("/"):
        raise SystemExit("Invalid backup sync prefix")
    access_key = credential(directory, "access_key_id")
    secret_key = credential(directory, "secret_access_key")
    host = parsed.hostname if parsed.port in (None, 443) else f"{parsed.hostname}:{parsed.port}"
    return {
        "hostname": parsed.hostname,
        "port": parsed.port or 443,
        "host": host,
        "base_path": base_path,
        "bucket": bucket,
        "region": region,
        "prefix": prefix,
        "access_key": access_key,
        "secret_key": secret_key,
    }


def sha256_file(path):
    digest = hashlib.sha256()
    size = 0
    with path.open("rb") as handle:
        while chunk := handle.read(CHUNK_SIZE):
            size += len(chunk)
            if size > MAX_SIZE:
                raise SystemExit(f"Refusing to upload oversized snapshot {path.name}")
            digest.update(chunk)
    if size == 0:
        raise SystemExit(f"Refusing to upload empty snapshot {path.name}")
    return digest.hexdigest(), size


def _hmac(key, message):
    return hmac.new(key, message.encode("utf-8"), hashlib.sha256).digest()


def sign_put(config, object_key, payload_sha256, content_length, *, now=None):
    moment = (now or datetime.now(timezone.utc)).astimezone(timezone.utc)
    amz_date = moment.strftime("%Y%m%dT%H%M%SZ")
    date_stamp = moment.strftime("%Y%m%d")
    raw_path = "/".join(part for part in (config["base_path"].lstrip("/"), config["bucket"], object_key) if part)
    canonical_uri = "/" + urllib.parse.quote(raw_path, safe="/-_.~")
    canonical_headers = (
        f"content-length:{content_length}\n"
        f"content-type:application/octet-stream\n"
        f"host:{config['host']}\n"
        f"x-amz-content-sha256:{payload_sha256}\n"
        f"x-amz-date:{amz_date}\n"
    )
    signed_headers = "content-length;content-type;host;x-amz-content-sha256;x-amz-date"
    canonical_request = "\n".join([
        "PUT", canonical_uri, "", canonical_headers, signed_headers, payload_sha256,
    ])
    scope = f"{date_stamp}/{config['region']}/s3/aws4_request"
    string_to_sign = "\n".join([
        "AWS4-HMAC-SHA256",
        amz_date,
        scope,
        hashlib.sha256(canonical_request.encode("utf-8")).hexdigest(),
    ])
    k_date = _hmac(("AWS4" + config["secret_key"]).encode("utf-8"), date_stamp)
    k_region = _hmac(k_date, config["region"])
    k_service = _hmac(k_region, "s3")
    k_signing = _hmac(k_service, "aws4_request")
    signature = hmac.new(k_signing, string_to_sign.encode("utf-8"), hashlib.sha256).hexdigest()
    headers = {
        "Host": config["host"],
        "Content-Type": "application/octet-stream",
        "Content-Length": str(content_length),
        "x-amz-content-sha256": payload_sha256,
        "x-amz-date": amz_date,
        "Authorization": (
            f"AWS4-HMAC-SHA256 Credential={config['access_key']}/{scope}, "
            f"SignedHeaders={signed_headers}, Signature={signature}"
        ),
        "User-Agent": "OrbiPin-Backup-Sync/1.0",
    }
    return canonical_uri, headers


def put_file(config, path, object_key, payload_sha256, size):
    uri, headers = sign_put(config, object_key, payload_sha256, size)
    context = ssl.create_default_context()
    conn = http.client.HTTPSConnection(config["hostname"], config["port"], timeout=120, context=context)
    try:
        conn.putrequest("PUT", uri, skip_host=True)
        for key, value in headers.items():
            conn.putheader(key, value)
        conn.endheaders()
        with path.open("rb") as handle:
            while chunk := handle.read(CHUNK_SIZE):
                conn.send(chunk)
        response = conn.getresponse()
        response.read(4096)
        if not 200 <= response.status < 300:
            raise SystemExit(f"Backup upload failed for {path.name} (HTTP {response.status})")
    except (OSError, http.client.HTTPException):
        raise SystemExit(f"Backup upload network error for {path.name}") from None
    finally:
        conn.close()


def snapshots(directory):
    if not directory.is_dir():
        return []
    found = []
    for entry in sorted(directory.iterdir()):
        if SNAPSHOT.fullmatch(entry.name) and not entry.is_symlink() and entry.is_file():
            found.append(entry)
    return found


def sync(backup_dir, state_dir, cred_dir, *, uploader=put_file):
    config = load_config(cred_dir)
    state_path = Path(state_dir) / "uploaded.json"
    state = json.loads(state_path.read_text(encoding="utf-8")) if state_path.is_file() else {}
    files = snapshots(Path(backup_dir))
    present = {item.name for item in files}
    state = {name: digest for name, digest in state.items() if name in present}
    uploaded = []
    for item in files:
        digest, size = sha256_file(item)
        if state.get(item.name) == digest:
            continue
        key = f"{config['prefix']}/{item.name}" if config["prefix"] else item.name
        uploader(config, item, key, digest, size)
        state[item.name] = digest
        tmp = state_path.with_suffix(".tmp")
        tmp.write_text(json.dumps(state, sort_keys=True), encoding="utf-8")
        tmp.replace(state_path)
        uploaded.append(item.name)
    tmp = state_path.with_suffix(".tmp")
    tmp.write_text(json.dumps(state, sort_keys=True), encoding="utf-8")
    tmp.replace(state_path)
    return uploaded


def main():
    cred_dir = os.environ.get("CREDENTIALS_DIRECTORY")
    state_dir = os.environ.get("STATE_DIRECTORY")
    if not cred_dir or not state_dir:
        raise SystemExit("Run through orbipin-backup-sync.service with systemd credentials and state")
    uploaded = sync(BACKUP_DIR, state_dir, cred_dir)
    if uploaded:
        print(f"Uploaded {len(uploaded)} encrypted snapshot(s): {', '.join(uploaded)}", flush=True)
    else:
        print("Encrypted snapshots already up to date.", flush=True)


if __name__ == "__main__":
    main()
