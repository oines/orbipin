"""iOS signing, TestFlight delivery, external beta promotion and manual App Review submissions."""

import base64
import contextlib
from datetime import datetime, timedelta, timezone
import http.client
import json
import os
from pathlib import Path
import plistlib
import re
import secrets
import shlex
import subprocess
import sys
import tempfile
import time
from urllib.parse import urlencode

APPLE = Path(__file__).resolve().parent.parent
APP = "com.orbipin.app"
WIDGET = APP + ".widgets"
INTERNAL_GROUP = "OrbiPin Internal"
EXTERNAL_GROUP = "Public Beta"
EXPIRY_WARNING_DAYS = 30


def require(value, message):
    if not value:
        raise SystemExit(message)
    return value


def setting(name):
    # Remove secrets from the inherited environment of build subprocesses.
    return require(os.environ.pop(name, ""), f"Missing environment secret {name}")


def decode(name):
    try:
        return base64.b64decode("".join(setting(name).split()), validate=True)
    except ValueError:
        raise SystemExit(f"Invalid Base64 for {name}") from None


def validate(version, build):
    require(re.fullmatch(r"[0-9]+(?:\.[0-9]+){1,2}", version), "Invalid version")
    require(re.fullmatch(r"[1-9][0-9]{0,3}(?:\.[0-9]{1,2}){0,2}", build), "Invalid build number")


def project_version():
    project = (APPLE / "project.yml").read_text(encoding="utf-8")
    values = re.findall(r"^[ \t]*MARKETING_VERSION[ \t]*:([^#\n]*)", project, re.MULTILINE)
    require(len(values) == 1, "Expected a single MARKETING_VERSION in apple/project.yml")
    version = re.fullmatch(r"""(["']?)([0-9]+(?:\.[0-9]+){1,2})\1""", values[0].strip())
    return require(version, "Invalid MARKETING_VERSION in apple/project.yml").group(2)


def run(*args, data=None):
    # The preflight calls altool before the signing assets are consumed.
    env = {k: v for k, v in os.environ.items() if not k.startswith(("IOS_", "ASC_"))}
    result = subprocess.run(args, cwd=APPLE, env=env, input=data, stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
    if result.returncode:
        message = f"{args[0]} failed during {args[1]} (exit {result.returncode})"
        if args[0] == "xcodebuild":
            # Emit a known category only. Xcode can print signing data and tokens.
            for pattern, hint in [
                (rb"bundle version must be higher|redundant binary|already been uploaded", "Build number conflict"),
                (rb"no signing certificate|no valid signing identities", "Check the distribution certificate"),
                (rb"provisioning profile|no profiles for", "Check app and widget provisioning profiles"),
                (rb"not authorized|authentication failed|unauthorized", "Check App Store Connect access"),
                (rb"validation failed", "Apple rejected archive validation"),
            ]:
                if re.search(pattern, result.stdout, re.I):
                    message += ". " + hint
                    break
        raise SystemExit(message)
    return result.stdout


def check_expiry(label, expiry, *, now=None):
    require(isinstance(expiry, datetime), f"Missing expiration date for {label}")
    if expiry.tzinfo is None:
        expiry = expiry.replace(tzinfo=timezone.utc)
    else:
        expiry = expiry.astimezone(timezone.utc)
    current = now or datetime.now(timezone.utc)
    remaining = expiry - current
    if remaining.total_seconds() <= 0:
        raise SystemExit(f"{label} expired on {expiry:%Y-%m-%d}")
    if remaining < timedelta(days=EXPIRY_WARNING_DAYS):
        print(f"::warning::{label} expires in {remaining.days} days ({expiry:%Y-%m-%d})", flush=True)


def check_certificate_expiry(cert_pem, *, now=None):
    output = run("openssl", "x509", "-noout", "-enddate", data=cert_pem).decode("ascii", errors="replace")
    match = re.search(r"notAfter=(.+)", output)
    require(match, "Could not read Apple Distribution certificate expiration date")
    raw = " ".join(match.group(1).strip().split())
    try:
        expiry = datetime.strptime(raw, "%b %d %H:%M:%S %Y GMT").replace(tzinfo=timezone.utc)
    except ValueError:
        raise SystemExit("Unexpected Apple Distribution certificate expiration format") from None
    check_expiry("Apple Distribution certificate", expiry, now=now)


@contextlib.contextmanager
def signing_identity(directory, certificate, password):
    p12 = directory / "distribution.p12"
    p12.write_bytes(certificate)
    keychain = directory / "signing.keychain-db"
    key = secrets.token_hex(32)
    previous = shlex.split(run("security", "list-keychains", "-d", "user").decode())
    run("security", "create-keychain", "-p", key, keychain)
    try:
        run("security", "set-keychain-settings", "-lut", "2700", keychain)
        run("security", "unlock-keychain", "-p", key, keychain)
        run("security", "import", p12, "-k", keychain, "-P", password, "-T", "/usr/bin/codesign")
        cert_pem = run("security", "find-certificate", "-c", "Apple Distribution", "-p", keychain)
        check_certificate_expiry(cert_pem)
        run("security", "set-key-partition-list", "-S", "apple-tool:,apple:,codesign:", "-s", "-k", key, keychain)
        run("security", "list-keychains", "-d", "user", "-s", keychain, *previous)
        yield
    finally:
        try:
            run("security", "list-keychains", "-d", "user", "-s", *previous)
        finally:
            run("security", "delete-keychain", keychain)


@contextlib.contextmanager
def profile(directory, raw, bundle):
    path = directory / (bundle + ".mobileprovision")
    path.write_bytes(raw)
    info = plistlib.loads(run("security", "cms", "-D", "-i", path))
    team, uuid, rights = info["TeamIdentifier"][0], info["UUID"], info["Entitlements"]
    require(re.fullmatch("[A-Z0-9]{10}", team) and re.fullmatch("[A-Fa-f0-9-]{36}", uuid),
            "Invalid profile metadata")
    check_expiry(f"Provisioning profile for {bundle}", info.get("ExpirationDate"))
    require(rights["application-identifier"].endswith("." + bundle) and
            not info.get("ProvisionedDevices") and not info.get("ProvisionsAllDevices") and
            not rights.get("get-task-allow") and rights.get("aps-environment") == "production" and
            "group.com.orbipin.app" in rights.get("com.apple.security.application-groups", []),
            f"Expected an App Store profile for {bundle} with App Groups and Push Notifications")
    if bundle == APP:
        require("Default" in rights.get("com.apple.developer.applesignin", []),
                "Enable Sign in with Apple on the app profile")
    profiles = Path.home() / "Library/Developer/Xcode/UserData/Provisioning Profiles"
    profiles.mkdir(parents=True, exist_ok=True)
    installed = profiles / (uuid + ".mobileprovision")
    with installed.open("xb") as output:
        output.write(raw)
    try:
        yield team, uuid
    finally:
        installed.unlink(missing_ok=True)


def check_archive(archive, version, build):
    app = archive / "Products/Applications/OrbiPin.app"
    for bundle, path in [(APP, app), (WIDGET, app / "PlugIns/OrbiPinWidgets.appex")]:
        info = plistlib.loads((path / "Info.plist").read_bytes())
        require(info["CFBundleIdentifier"] == bundle and info["CFBundleShortVersionString"] == version
                and info["CFBundleVersion"] == build, f"Unexpected version or bundle ID for {bundle}")


def archive_args(archive, directory, team, version, build):
    return ("xcodebuild", "archive", "-project", "OrbiPin.xcodeproj", "-scheme", "OrbiPin",
            "-configuration", "Release", "-destination", "generic/platform=iOS", "-archivePath", archive,
            "-derivedDataPath", directory / "DerivedData", "COMPILER_INDEX_STORE_ENABLE=NO",
            f"MARKETING_VERSION={version}", f"CURRENT_PROJECT_VERSION={build}", f"DEVELOPMENT_TEAM={team}")


def export_args(archive, directory, team, *, internal_only=True, profiles=None):
    options = directory / "ExportOptions.plist"
    settings = {
        "method": "app-store-connect", "destination": "upload", "teamID": team,
        "manageAppVersionAndBuildNumber": False, "uploadSymbols": True,
        "testFlightInternalTestingOnly": internal_only, "signingStyle": "automatic",
    }
    if profiles is not None:
        settings.update(signingStyle="manual", signingCertificate="Apple Distribution",
                        provisioningProfiles=profiles)
    options.write_bytes(plistlib.dumps(settings))
    return ("xcodebuild", "-exportArchive", "-archivePath", archive, "-exportOptionsPlist", options,
            "-exportPath", directory / "export")


def upload(directory, version, build, api_key, issuer, p8, *, internal_only):
    certificate, password = decode("IOS_DISTRIBUTION_P12_BASE64"), setting("IOS_DISTRIBUTION_PASSWORD")
    app, extension = decode("IOS_APP_PROFILE_BASE64"), decode("IOS_WIDGETS_PROFILE_BASE64")
    archive = directory / "OrbiPin.xcarchive"
    print("Checking signing assets", flush=True)
    with contextlib.ExitStack() as stack:
        team, app_id = stack.enter_context(profile(directory, app, APP))
        widget_team, widget_id = stack.enter_context(profile(directory, extension, WIDGET))
        require(team == widget_team, "App and widget must belong to the same team")
        stack.enter_context(signing_identity(directory, certificate, password))
        print("Archiving OrbiPin and its WidgetKit extension", flush=True)
        run(*archive_args(archive, directory, team, version, build),
            "CODE_SIGN_STYLE=Manual", "CODE_SIGN_IDENTITY=Apple Distribution",
            f"ORBIPIN_APP_PROFILE={app_id}", f"ORBIPIN_WIDGET_PROFILE={widget_id}")
        check_archive(archive, version, build)
        print("Uploading archive to App Store Connect", flush=True)
        run(*export_args(archive, directory, team, internal_only=internal_only,
                         profiles={APP: app_id, WIDGET: widget_id}),
            "-authenticationKeyPath", p8, "-authenticationKeyIssuerID", issuer, "-authenticationKeyID", api_key)
    print("Upload accepted by App Store Connect.", flush=True)


def _b64url(data):
    return base64.urlsafe_b64encode(data).rstrip(b"=").decode("ascii")


def _der_to_es256(der):
    def read_len(buf, pos):
        require(pos < len(buf), "Invalid DER ECDSA signature")
        first = buf[pos]
        pos += 1
        if first < 0x80:
            return first, pos
        count = first & 0x7F
        require(count in (1, 2) and pos + count <= len(buf), "Invalid DER ECDSA signature length")
        return int.from_bytes(buf[pos:pos + count], "big"), pos + count

    require(len(der) >= 8 and der[0] == 0x30, "Invalid DER ECDSA signature")
    seq_len, pos = read_len(der, 1)
    require(pos + seq_len == len(der), "Truncated DER ECDSA signature")
    parts = []
    for _ in range(2):
        require(pos < len(der) and der[pos] == 0x02, "Invalid DER ECDSA signature integer")
        size, pos = read_len(der, pos + 1)
        require(size > 0 and pos + size <= len(der), "Invalid DER ECDSA integer length")
        raw = der[pos:pos + size]
        pos += size
        if len(raw) == 33 and raw[0] == 0:
            raw = raw[1:]
        require(len(raw) <= 32, "Unexpected ECDSA coordinate size")
        parts.append(raw.rjust(32, b"\x00"))
    require(pos == len(der), "Unexpected trailing bytes in DER ECDSA signature")
    return parts[0] + parts[1]


def mint_jwt(api_key, issuer, p8, *, now=None):
    # Sign App Store Connect ES256 tokens with OpenSSL so polling and promotions can run on Linux.
    issued = int(time.time() if now is None else now)
    header = _b64url(json.dumps({"alg": "ES256", "kid": api_key, "typ": "JWT"}, separators=(",", ":")).encode("ascii"))
    payload = _b64url(json.dumps(
        {"iss": issuer, "iat": issued, "exp": issued + 1140, "aud": "appstoreconnect-v1"},
        separators=(",", ":"),
    ).encode("ascii"))
    signing_input = f"{header}.{payload}".encode("ascii")
    der = run("openssl", "dgst", "-sha256", "-sign", p8, data=signing_input)
    return f"{header}.{payload}.{_b64url(_der_to_es256(der))}"


def apple_api(api_key, issuer, p8):
    token = None

    def request(method, path, filters=None, data=None, *, optional=False):
        nonlocal token
        url = "/v1/" + path
        if filters:
            url += "?" + urlencode({f"filter[{k}]": v for k, v in filters.items()})
        body = json.dumps({"data": data}) if data is not None else None
        # Only retry reads. An interrupted App Review mutation may already have succeeded.
        for attempt in range(3):
            if token is None:
                token = mint_jwt(api_key, issuer, p8)
            headers = {"Authorization": "Bearer " + token, "Content-Type": "application/json"}
            try:
                with contextlib.closing(http.client.HTTPSConnection("api.appstoreconnect.apple.com", timeout=30)) as conn:
                    conn.request(method, url, body, headers)
                    response = conn.getresponse()
                    status, payload = response.status, response.read()
            except (OSError, http.client.HTTPException):
                status = None
            if status and 200 <= status < 300:
                return json.loads(payload)["data"] if payload else None
            if optional and method == "GET" and status == 404:
                return None
            if method != "GET" or attempt == 2:
                break
            if status == 401:
                token = None
            elif status is None or status in (408, 429) or status >= 500:
                time.sleep(5 * (attempt + 1))
            else:
                break
        raise SystemExit(f"App Store Connect {method} {path.split('/')[0]} failed ({status or 'network error'}). "
                         "Check permissions, metadata and draft submissions before retrying.")

    return request


def deliver(request, version, build, publish, *, internal_only, rerun, phase="all", poll_interval=15):
    require(phase in ("all", "upload", "wait"), "Unexpected delivery phase")
    label = f"OrbiPin {version} ({build})"
    audience = "INTERNAL_ONLY" if internal_only else "APP_STORE_ELIGIBLE"
    kind = "internal testing" if internal_only else "TestFlight"
    apps = request("GET", "apps", filters={"bundleId": APP})
    require(len(apps) == 1, "Expected one OrbiPin app in App Store Connect")
    app_id = apps[0]["id"]
    groups = request("GET", "betaGroups", filters={"app": app_id})
    internal = [g["id"] for g in groups if g["attributes"].get("name") == INTERNAL_GROUP
                and g["attributes"].get("isInternalGroup") is True]
    require(len(internal) == 1, f"Expected one internal group named {INTERNAL_GROUP}")
    filters = {"app": app_id, "version": build, "preReleaseVersion.version": version,
               "preReleaseVersion.platform": "IOS"}

    def lookup():
        matches = request("GET", "builds", filters=filters)
        require(len(matches) <= 1, f"Multiple builds match {label}")
        return matches[0] if matches else None

    target = None
    if phase in ("all", "upload"):
        target = lookup()
        if target:
            require(rerun, f"{label} already exists. Check the build number before starting a new run.")
            print(f"{label} already exists in App Store Connect; skipping upload on rerun.", flush=True)
        else:
            print(f"Publishing {label} for {kind}", flush=True)
            publish()
        if phase == "upload":
            return

    deadline = time.monotonic() + 30 * 60
    waiting = "Apple to register the upload"
    while time.monotonic() < deadline:
        target = target or lookup()
        if target:
            attrs = target["attributes"]
            state = attrs.get("processingState")
            if state in ("INVALID", "FAILED"):
                raise SystemExit(f"Apple marked {label} {state}. Check the upload in App Store Connect.")
            require(not attrs.get("expired"), f"{label} has expired")
            waiting = "Apple to finish processing"
            if state == "VALID":
                actual = attrs.get("buildAudienceType")
                require(actual == audience, f"{label} audience is {actual}, expected {audience}")
                # The Developer key can filter builds by group but cannot list groups on a build.
                assigned = request("GET", "builds", filters=filters | {"betaGroups": internal[0]})
                if any(item["id"] == target["id"] for item in assigned):
                    print(f"{label} is valid ({audience}) and assigned to {INTERNAL_GROUP}.", flush=True)
                    return
                waiting = f"assignment to {INTERNAL_GROUP}"
        print(f"{label} is waiting for {waiting}.", flush=True)
        time.sleep(poll_interval)
        target = None
    raise SystemExit(f"Timed out waiting for {waiting} for {label}. Check TestFlight and re-run this job.")


def promote_beta(request, version, build, group_name, notes=None):
    group_name = (group_name or "").strip()
    require(group_name and len(group_name) <= 100 and not re.search(r"[\r\n\t]", group_name),
            "Invalid external TestFlight group name")

    def one(path, **filters):
        items = request("GET", path, filters=filters)
        require(len(items) == 1, f"Expected one matching {path.split('/')[-1]} resource")
        return items[0]

    app_id = one("apps", bundleId=APP)["id"]
    groups = request("GET", "betaGroups", filters={"app": app_id})
    external = [g["id"] for g in groups if g["attributes"].get("name") == group_name
                and g["attributes"].get("isInternalGroup") is False]
    require(len(external) == 1, f"Expected one external group named {group_name}")
    group_id = external[0]

    filters = {
        "app": app_id, "version": build, "processingState": "VALID", "expired": "false",
        "buildAudienceType": "APP_STORE_ELIGIBLE",
        "preReleaseVersion.version": version, "preReleaseVersion.platform": "IOS",
    }
    build_id = one("builds", **filters)["id"]

    cleaned = {locale: text.strip() for locale, text in (notes or {}).items() if text and text.strip()}
    if cleaned:
        for locale, text in cleaned.items():
            require(len(text) <= 4000, f"Release notes for {locale} exceed 4000 characters")
        existing_locs = {
            item["attributes"]["locale"]: item["id"]
            for item in request("GET", f"builds/{build_id}/betaBuildLocalizations")
        }
        for locale, text in cleaned.items():
            if locale in existing_locs:
                request("PATCH", f"betaBuildLocalizations/{existing_locs[locale]}", data={
                    "type": "betaBuildLocalizations", "id": existing_locs[locale],
                    "attributes": {"whatsNew": text},
                })
            else:
                request("POST", "betaBuildLocalizations", data={
                    "type": "betaBuildLocalizations",
                    "attributes": {"locale": locale, "whatsNew": text},
                    "relationships": {"build": {"data": {"type": "builds", "id": build_id}}},
                })

    assigned = request("GET", "builds", filters=filters | {"betaGroups": group_id})
    if not any(item["id"] == build_id for item in assigned):
        request("POST", f"betaGroups/{group_id}/relationships/builds",
                data=[{"type": "builds", "id": build_id}])

    submission = request("GET", f"builds/{build_id}/betaAppReviewSubmission", optional=True)
    state = submission["attributes"].get("betaReviewState") if submission else None
    if state == "REJECTED":
        raise SystemExit(f"OrbiPin {version} ({build}) was rejected by Beta App Review. Upload a fixed build.")
    if state in ("WAITING_FOR_REVIEW", "IN_REVIEW", "APPROVED"):
        print(f"OrbiPin {version} ({build}) assigned to {group_name} (Beta App Review: {state}).", flush=True)
        return
    request("POST", "betaAppReviewSubmissions", data={
        "type": "betaAppReviewSubmissions",
        "relationships": {"build": {"data": {"type": "builds", "id": build_id}}},
    })
    print(f"OrbiPin {version} ({build}) assigned to {group_name} and submitted for Beta App Review.", flush=True)


def submit(request, version, build):
    def one(path, **filters):
        items = request("GET", path, filters=filters)
        require(len(items) == 1, f"Expected one matching {path.split('/')[-1]} resource")
        return items[0]

    app_id = one("apps", bundleId=APP)["id"]
    release = one(f"apps/{app_id}/appStoreVersions", platform="IOS", versionString=version)
    require(release["attributes"]["releaseType"] == "MANUAL",
            "Choose manual release in App Store Connect before submitting for review")
    target = one("builds", app=app_id, version=build, processingState="VALID", expired="false",
                 buildAudienceType="APP_STORE_ELIGIBLE",
                 **{"preReleaseVersion.version": version, "preReleaseVersion.platform": "IOS"})
    # Never submit an unrelated draft or silently replace a manually selected build.
    selected = request("GET", f"appStoreVersions/{release['id']}/relationships/build")
    if selected:
        require(selected["id"] == target["id"], "Another build is selected in App Store Connect")
    else:
        request("PATCH", f"appStoreVersions/{release['id']}/relationships/build",
                data={"type": "builds", "id": target["id"]})

    draft = request("POST", "reviewSubmissions", data={
        "type": "reviewSubmissions", "attributes": {"platform": "IOS"},
        "relationships": {"app": {"data": {"type": "apps", "id": app_id}}},
    })
    request("POST", "reviewSubmissionItems", data={
        "type": "reviewSubmissionItems", "relationships": {
            "reviewSubmission": {"data": {"type": "reviewSubmissions", "id": draft["id"]}},
            "appStoreVersion": {"data": {"type": "appStoreVersions", "id": release["id"]}},
        },
    })
    request("PATCH", f"reviewSubmissions/{draft['id']}", data={
        "type": "reviewSubmissions", "id": draft["id"], "attributes": {"submitted": True},
    })


def main(destination, phase="all"):
    require(os.environ.get("GITHUB_ACTIONS") == "true" and os.environ.get("GITHUB_REF") == "refs/heads/main"
            and os.environ.get("GITHUB_REPOSITORY") == "oines/orbipin"
            and os.environ.get("GITHUB_EVENT_NAME") == "workflow_dispatch",
            "Requires a manual dispatch on oines/orbipin main")
    require(destination in ("internal", "testflight", "beta", "appstore"), "Unexpected release destination")
    require(phase == "all" or destination in ("internal", "testflight"), "Unexpected phase flag")
    if destination in ("internal", "testflight"):
        version = os.environ.pop("VERSION", "").strip() or project_version()
        build = setting("BUILD")
    else:
        version, build = setting("VERSION"), setting("BUILD")
    validate(version, build)
    key, issuer = setting("ASC_KEY_ID"), setting("ASC_ISSUER_ID")
    require(re.fullmatch("[A-Z0-9]{10}", key) and re.fullmatch("[A-Fa-f0-9-]{36}", issuer),
            "Expected an App Store Connect team key ID and issuer ID")
    os.umask(0o077)
    with tempfile.TemporaryDirectory() as root:
        directory = Path(root)
        p8 = directory / f"AuthKey_{key}.p8"
        p8.write_bytes(decode("ASC_KEY_P8_BASE64"))
        api = apple_api(key, issuer, p8)
        if destination in ("internal", "testflight"):
            internal_only = destination == "internal"
            deliver(api, version, build,
                    lambda: upload(directory, version, build, key, issuer, p8, internal_only=internal_only),
                    internal_only=internal_only,
                    rerun=int(os.environ.get("GITHUB_RUN_ATTEMPT", "1")) > 1,
                    phase=phase)
        elif destination == "beta":
            group = os.environ.pop("BETA_GROUP", "").strip() or EXTERNAL_GROUP
            notes = {
                "en-US": os.environ.pop("WHATS_NEW_EN", ""),
                "zh-Hans": os.environ.pop("WHATS_NEW_ZH", ""),
            }
            promote_beta(api, version, build, group, notes)
        else:
            submit(api, version, build)
            print("Submitted for App Review. Release manually in App Store Connect after approval.")


def cli(argv):
    require(len(argv) in (1, 2), "Usage: release.py <destination> [--upload-only|--wait-only]")
    phase = "all"
    if len(argv) == 2:
        phase = {"--upload-only": "upload", "--wait-only": "wait"}.get(argv[1])
        require(phase, f"Unexpected flag {argv[1]}")
    main(argv[0], phase=phase)


if __name__ == "__main__":
    cli(sys.argv[1:])
