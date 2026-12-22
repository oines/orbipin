#!/usr/bin/env python3
"""Check public routing, private caching and login rejection without real tokens."""
import http.client
import json
import urllib.error
import urllib.parse
import urllib.request

BASE = "https://orbipin.oines.dev"


def check_https_redirect():
    # The tunnel's local hop is HTTP. Never serve the public API over plaintext.
    path = "/api/v1/health"
    conn = http.client.HTTPConnection(urllib.parse.urlsplit(BASE).hostname, timeout=12)
    try:
        conn.request("GET", path)
        with conn.getresponse() as res:
            if res.status not in (301, 308) or res.getheader("Location") != BASE + path:
                raise RuntimeError("expected an HTTP redirect to the public HTTPS endpoint")
            print(res.status, "HTTP to HTTPS")
    finally:
        conn.close()


def check(path, status, data=None):
    req = urllib.request.Request(BASE + path, data=data, headers={
        "User-Agent": "OrbiPin-Release/1.0", "Content-Type": "application/json"
    })
    try:
        res = urllib.request.urlopen(req, timeout=12)
    except urllib.error.HTTPError as error:
        res = error
    with res:
        if res.status != status:
            raise RuntimeError(f"{path} returned {res.status} (expected {status})")
        if "no-store" not in res.headers.get("Cache-Control", "") or res.headers.get("CF-Cache-Status") == "HIT":
            raise RuntimeError(f"unexpected cache policy for {path}")
        if path == "/api/v1/health" and not res.headers.get("X-Request-ID"):
            raise RuntimeError("missing server request ID")
        if path.startswith(("/privacy?", "/support?")):
            csp = res.headers.get("Content-Security-Policy", "")
            if "script-src 'self'" not in {rule.strip() for rule in csp.split(";")}:
                raise RuntimeError(f"unexpected script policy for {path}")
        print(res.status, path)
        return res.read()


if __name__ == "__main__":
    check_https_redirect()
    if json.loads(check("/api/v1/health", 200)).get("ok") is not True:
        raise RuntimeError("unexpected health response")
    check("/readyz", 404)
    for path, chinese, english in (
        ("/privacy", "隐私政策", "Privacy Policy"),
        ("/support", "使用帮助", "Support"),
    ):
        for lang, title in (("zh", chinese), ("en", english)):
            html = check(f"{path}?lang={lang}", 200).decode("utf-8")
            if f"<title>{title}" not in html:
                raise RuntimeError(f"unexpected {lang} page at {path}")
            if '<a href="mailto:lky02@icloud.com">lky02@icloud.com</a>' not in html or "data-cfemail" in html:
                raise RuntimeError(f"missing or rewritten contact link on {lang} page at {path}")
    if BASE.encode() not in check("/skill.md", 200):
        raise RuntimeError("unexpected Skill base URL")
    nonce = json.loads(check("/api/v1/auth/apple/challenge", 200, b""))["nonce"]
    if not isinstance(nonce, str) or len(nonce) < 40:
        raise RuntimeError("unexpected login challenge")
    check("/api/v1/auth/apple", 401, json.dumps({
        "nonce": nonce, "identityToken": "invalid", "authorizationCode": "invalid",
        "device": {"name": "smoke", "platform": "ios"}
    }).encode())
    check("/api/v1/device/state", 401)
    check("/api/v1/ws", 401)
    check("/api/v1/pair", 404, b"{}")
    check("/s/invalid/SKILL.md", 404)
