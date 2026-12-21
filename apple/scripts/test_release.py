"""Exercise release safeguards without an Apple account or signing identity."""

from contextlib import redirect_stdout
from datetime import datetime, timedelta, timezone
from io import StringIO
import plistlib
import tempfile
from pathlib import Path
import unittest
from unittest.mock import Mock, call, patch

import release


class AppStore:
    def __init__(self, selected=None, release_type="MANUAL"):
        self.selected = selected
        self.release_type = release_type
        self.mutations = []
        self.queries = {}

    def __call__(self, method, path, filters=None, data=None, *, optional=False):
        if method == "GET":
            self.queries[path] = filters
            return {
                "apps": [{"id": "app"}],
                "apps/app/appStoreVersions": [{"id": "ios", "attributes": {"releaseType": self.release_type}}],
                "builds": [{"id": "tested"}],
                "appStoreVersions/ios/relationships/build": self.selected,
            }[path]
        self.mutations.append((method, path, data))
        if path == "reviewSubmissions":
            return {"id": "new-review"}


class ReleaseTests(unittest.TestCase):
    def test_rejects_automatic_and_untrusted_runs_before_reading_secrets(self):
        for destination in ("testflight", "internal", "beta", "appstore"):
            for override in [
                {"GITHUB_EVENT_NAME": "push"}, {"GITHUB_EVENT_NAME": "pull_request"},
                {"GITHUB_REPOSITORY": "fork/orbipin"}, {"GITHUB_REF": "refs/heads/dev"},
                {"GITHUB_ACTIONS": "false"},
            ]:
                with self.subTest(override, destination=destination), patch.dict("os.environ", DISPATCH | override, clear=True), \
                        patch.object(release, "setting") as setting, self.assertRaisesRegex(SystemExit, "manual dispatch"):
                    release.main(destination)
                setting.assert_not_called()

    def test_manual_upload_must_specify_a_build_even_with_a_run_number(self):
        with patch.dict("os.environ", DISPATCH | {"BUILD": ""}, clear=True), self.assertRaisesRegex(SystemExit, "BUILD"):
            release.main("testflight")

    def test_rejects_ambiguous_identifiers_before_any_upload(self):
        release.validate("1.2.3", "123")
        for version, build in [("latest", "1"), ("1.2", "1\n"), ("1.0", "0"), ("2.1", "1*")]:
            with self.assertRaises(SystemExit):
                release.validate(version, build)

    def test_dispatch_forwards_the_explicit_distribution_choice_through_deliver(self):
        env = {"GITHUB_ACTIONS": "true", "GITHUB_REF": "refs/heads/main",
               "GITHUB_REPOSITORY": "oines/orbipin",
               "GITHUB_EVENT_NAME": "workflow_dispatch", "VERSION": "1.0", "BUILD": "2",
               "ASC_KEY_ID": "A" * 10, "ASC_ISSUER_ID": "B" * 36, "ASC_KEY_P8_BASE64": "YQ=="}
        for destination, expected in [("internal", True), ("testflight", False)]:
            with patch.dict("os.environ", env, clear=True), patch.object(release, "apple_api") as api, \
                    patch.object(release, "deliver") as deliver, patch.object(release, "upload") as upload:
                release.main(destination)
                self.assertEqual(deliver.call_args.args[:3], (api.return_value, "1.0", "2"))
                self.assertEqual(deliver.call_args.kwargs, {"internal_only": expected, "rerun": False, "phase": "all"})
                deliver.call_args.args[3]()
                self.assertIs(upload.call_args.kwargs["internal_only"], expected)

    def test_dispatch_upload_defaults_version_to_project_yml_when_omitted(self):
        env = {"GITHUB_ACTIONS": "true", "GITHUB_REF": "refs/heads/main",
               "GITHUB_REPOSITORY": "oines/orbipin",
               "GITHUB_EVENT_NAME": "workflow_dispatch", "VERSION": "", "BUILD": "19.1",
               "ASC_KEY_ID": "A" * 10, "ASC_ISSUER_ID": "B" * 36, "ASC_KEY_P8_BASE64": "YQ=="}
        with patch.dict("os.environ", env, clear=True), patch.object(release, "apple_api"), \
                patch.object(Path, "read_text", return_value='  MARKETING_VERSION: "1.2"\n'), \
                patch.object(release, "deliver") as deliver:
            release.main("testflight")
        self.assertEqual(deliver.call_args.args[1:3], ("1.2", "19.1"))

    def test_both_upload_modes_keep_manual_signing_and_explicit_build_number(self):
        profiles = {release.APP: "main", release.WIDGET: "widget"}
        with tempfile.TemporaryDirectory() as tmp:
            for internal in (True, False):
                args = release.export_args("app.xcarchive", Path(tmp), "team",
                                           internal_only=internal, profiles=profiles)
                options = plistlib.loads(args[args.index("-exportOptionsPlist") + 1].read_bytes())
                self.assertIs(options["testFlightInternalTestingOnly"], internal)
                self.assertFalse(options["manageAppVersionAndBuildNumber"])
                self.assertEqual(options["signingStyle"], "manual")
                self.assertEqual(options["provisioningProfiles"], profiles)

    def test_selects_only_the_requested_nonexpired_ios_build(self):
        api = AppStore()
        release.submit(api, "2.1", "42")
        self.assertEqual(api.queries["apps"], {"bundleId": "com.orbipin.app"})
        self.assertEqual(api.queries["apps/app/appStoreVersions"], {"platform": "IOS", "versionString": "2.1"})
        self.assertEqual(api.queries["builds"], {
            "app": "app", "version": "42", "processingState": "VALID", "expired": "false",
            "buildAudienceType": "APP_STORE_ELIGIBLE",
            "preReleaseVersion.version": "2.1", "preReleaseVersion.platform": "IOS",
        })
        self.assertEqual(api.mutations[0], ("PATCH", "appStoreVersions/ios/relationships/build",
                                           {"type": "builds", "id": "tested"}))
        self.assertEqual(api.mutations[2][2]["relationships"]["appStoreVersion"]["data"]["id"], "ios")
        self.assertEqual(api.mutations[2][2]["relationships"]["reviewSubmission"]["data"]["id"], "new-review")
        self.assertEqual(api.mutations[3][1], "reviewSubmissions/new-review")
        self.assertEqual(api.mutations[3][2]["attributes"], {"submitted": True})

    def test_rejects_different_build_or_automatic_publication(self):
        for api in [AppStore(selected={"id": "other"}), AppStore(release_type="AFTER_APPROVAL")]:
            with self.assertRaises(SystemExit):
                release.submit(api, "2.1", "42")
            self.assertEqual(api.mutations, [])

    def test_cannot_accidentally_submit_an_unrelated_draft(self):
        api = AppStore(selected={"id": "tested"})
        release.submit(api, "2.1", "42")
        self.assertEqual([path for _, path, _ in api.mutations], [
            "reviewSubmissions", "reviewSubmissionItems", "reviewSubmissions/new-review"
        ])


DISPATCH = {"GITHUB_ACTIONS": "true", "GITHUB_REF": "refs/heads/main", "GITHUB_REPOSITORY": "oines/orbipin",
            "GITHUB_EVENT_NAME": "workflow_dispatch", "GITHUB_RUN_NUMBER": "199", "GITHUB_RUN_ATTEMPT": "1",
            "VERSION": "1.1", "BUILD": "18",
            "ASC_KEY_ID": "A" * 10, "ASC_ISSUER_ID": "B" * 36, "ASC_KEY_P8_BASE64": "YQ=="}


def build(state="VALID", audience="APP_STORE_ELIGIBLE", expired=False):
    return [{"id": "ios", "attributes": {"processingState": state, "buildAudienceType": audience, "expired": expired}}]


class DeliveryTests(unittest.TestCase):
    apps = [{"id": "app"}]
    groups = [{"id": "group", "attributes": {"name": "OrbiPin Internal", "isInternalGroup": True}}]

    def test_project_version_rejects_missing_ambiguous_or_invalid_values(self):
        for project in ["", "MARKETING_VERSION: 1.0\nMARKETING_VERSION: 2.0", "MARKETING_VERSION: $(VERSION)"]:
            with patch.object(Path, "read_text", return_value=project), self.assertRaises(SystemExit):
                release.project_version()

    def test_manual_upload_uses_requested_build_and_waits_for_internal_group(self):
        api = Mock(side_effect=[self.apps, self.groups, [], [], build("PROCESSING", audience=None), build(),
                                [{"id": "unrelated"}], build(), [{"id": "ios"}]])
        with patch.dict("os.environ", DISPATCH, clear=True), patch.object(release, "apple_api", return_value=api), \
                patch.object(release, "upload") as upload, patch("release.time.sleep"):
            release.main("testflight")
        upload.assert_called_once()
        self.assertEqual(upload.call_args.args[1:3], ("1.1", "18"))
        self.assertEqual(upload.call_args.kwargs, {"internal_only": False})
        filters = {"app": "app", "version": "18", "preReleaseVersion.version": "1.1",
                   "preReleaseVersion.platform": "IOS"}
        lookup = call("GET", "builds", filters=filters)
        assigned = call("GET", "builds", filters=filters | {"betaGroups": "group"})
        self.assertEqual(api.call_args_list, [call("GET", "apps", filters={"bundleId": "com.orbipin.app"}),
                                               call("GET", "betaGroups", filters={"app": "app"}),
                                               lookup, lookup, lookup, lookup, assigned, lookup, assigned])

    def test_requires_one_matching_internal_group_before_upload(self):
        external = [{"id": "external", "attributes": {"name": "OrbiPin Internal", "isInternalGroup": False}}]
        for groups in [[], external, self.groups * 2]:
            publish = Mock()
            with self.assertRaisesRegex(SystemExit, "Expected one internal group"):
                release.deliver(Mock(side_effect=[self.apps, groups]), "1.0", "18", publish,
                                internal_only=False, rerun=False)
            publish.assert_not_called()

    def test_retry_verifies_existing_build_without_republishing(self):
        api = Mock(side_effect=[self.apps, self.groups, build(), [{"id": "ios"}]])
        with patch.dict("os.environ", DISPATCH | {"GITHUB_RUN_ATTEMPT": "2"}, clear=True), \
                patch.object(release, "apple_api", return_value=api), patch.object(release, "upload") as upload:
            release.main("testflight")
        upload.assert_not_called()
        self.assertEqual(api.call_args.kwargs["filters"]["betaGroups"], "group")

    def test_cannot_reuse_a_conflicting_invalid_or_expired_build(self):
        publish = Mock()
        for existing, internal_only, rerun, message in [
            (build(), False, False, "already exists"),
            (build(audience="INTERNAL_ONLY"), False, True, "expected APP_STORE_ELIGIBLE"),
            (build(audience="APP_STORE_ELIGIBLE"), True, True, "expected INTERNAL_ONLY"),
            (build(state="INVALID"), False, True, "INVALID"),
            (build(state="FAILED"), False, True, "FAILED"),
            (build(expired=True), False, True, "expired"),
        ]:
            api = Mock(side_effect=[self.apps, self.groups, existing])
            with self.subTest(message), self.assertRaisesRegex(SystemExit, message):
                release.deliver(api, "1.0", "18", publish, internal_only=internal_only, rerun=rerun)
        publish.assert_not_called()

    def test_valid_build_without_internal_group_times_out(self):
        api = Mock(side_effect=[self.apps, self.groups, [], build(), []])
        with patch("release.time.monotonic", side_effect=[0, 1, 1900]), patch("release.time.sleep"), \
                self.assertRaisesRegex(SystemExit, "Timed out.*OrbiPin Internal"):
            release.deliver(api, "1.0", "18", Mock(), internal_only=False, rerun=False)

    def test_expired_jwt_and_transient_read_errors_are_retried(self):
        def response(status):
            return Mock(status=status, read=Mock(return_value=b'{"data":[]}'))

        with patch("release.http.client.HTTPSConnection") as connection, patch("release.time.sleep"), \
                patch.object(release, "mint_jwt", side_effect=["eyJ1.payload.first", "eyJ2.payload.next"]) as mint:
            request = release.apple_api("key", "issuer", Path("fake"))
            client = connection.return_value
            client.getresponse.side_effect = [response(401), TimeoutError(), response(200),
                                              response(429), response(503), response(200),
                                              response(404), response(503)]
            self.assertEqual(request("GET", "apps"), [])
            self.assertEqual(request("GET", "builds"), [])
            self.assertIsNone(request("GET", "builds/ios/betaAppReviewSubmission", optional=True))
            self.assertEqual(mint.call_count, 2)
            with self.assertRaisesRegex(SystemExit, "503"):
                request("POST", "reviewSubmissions")
            self.assertEqual(client.request.call_count, 8)

    def test_upload_only_and_wait_only_phases_split_macos_and_linux_work(self):
        api_upload = Mock(side_effect=[self.apps, self.groups, []])
        with patch.dict("os.environ", DISPATCH, clear=True), patch.object(release, "apple_api", return_value=api_upload), \
                patch.object(release, "upload") as upload, patch("release.time.sleep") as sleep:
            release.cli(["testflight", "--upload-only"])
        upload.assert_called_once()
        sleep.assert_not_called()
        self.assertEqual(api_upload.call_count, 3)

        api_wait = Mock(side_effect=[self.apps, self.groups, build("PROCESSING", audience=None), build(), [{"id": "ios"}]])
        with patch.dict("os.environ", DISPATCH, clear=True), patch.object(release, "apple_api", return_value=api_wait), \
                patch.object(release, "upload") as upload, patch("release.time.sleep") as sleep:
            release.cli(["testflight", "--wait-only"])
        upload.assert_not_called()
        sleep.assert_called_once_with(15)

        for bad in ([], ["testflight", "--bogus"], ["beta", "--upload-only"], ["appstore", "--wait-only"]):
            with self.subTest(bad), patch.dict("os.environ", DISPATCH, clear=True), self.assertRaises(SystemExit):
                release.cli(bad)

    def test_mint_jwt_produces_verifiable_es256_token(self):
        import base64
        import json
        import subprocess

        def der_int(raw):
            raw = raw.lstrip(b"\x00") or b"\x00"
            if raw[0] & 0x80:
                raw = b"\x00" + raw
            return bytes([0x02, len(raw)]) + raw

        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            priv = root / "key.p8"
            pub = root / "key.pub"
            msg = root / "msg"
            sig_file = root / "sig.der"
            subprocess.run(["openssl", "ecparam", "-name", "prime256v1", "-genkey", "-noout", "-out", str(priv)],
                           check=True, capture_output=True)
            subprocess.run(["openssl", "pkey", "-in", str(priv), "-pubout", "-out", str(pub)],
                           check=True, capture_output=True)
            token = release.mint_jwt("KEYID12345", "11111111-2222-3333-4444-555555555555", priv, now=1700000000)
            parts = token.split(".")
            self.assertEqual(len(parts), 3)
            decode_part = lambda s: base64.urlsafe_b64decode(s + "=" * (-len(s) % 4))
            self.assertEqual(json.loads(decode_part(parts[0])), {"alg": "ES256", "kid": "KEYID12345", "typ": "JWT"})
            self.assertEqual(json.loads(decode_part(parts[1])), {
                "iss": "11111111-2222-3333-4444-555555555555",
                "iat": 1700000000,
                "exp": 1700001140,
                "aud": "appstoreconnect-v1",
            })
            raw_sig = decode_part(parts[2])
            self.assertEqual(len(raw_sig), 64)
            body = der_int(raw_sig[:32]) + der_int(raw_sig[32:])
            sig_file.write_bytes(bytes([0x30, len(body)]) + body)
            msg.write_bytes(f"{parts[0]}.{parts[1]}".encode("ascii"))
            verify = subprocess.run(["openssl", "dgst", "-sha256", "-verify", str(pub),
                                     "-signature", str(sig_file), str(msg)],
                                    check=True, capture_output=True, text=True)
            self.assertIn("Verified OK", verify.stdout)

    def test_der_to_es256_handles_padding_leading_zeros_and_rejects_malformed(self):
        # r has leading zero byte (33 bytes in DER), s is short (31 bytes in DER)
        r = b"\x00" + b"\x80" + b"\x11" * 31
        s = b"\x22" * 31
        body = bytes([0x02, len(r)]) + r + bytes([0x02, len(s)]) + s
        raw = release._der_to_es256(bytes([0x30, len(body)]) + body)
        self.assertEqual(raw, (b"\x80" + b"\x11" * 31) + (b"\x00" + b"\x22" * 31))
        for bad in (b"", b"\x31\x06\x02\x01\x01\x02\x01\x01", bytes([0x30, len(body)]) + body + b"\x00"):
            with self.subTest(bad), self.assertRaises(SystemExit):
                release._der_to_es256(bad)

    def test_xcode_errors_reveal_only_a_known_category(self):
        with patch.dict("os.environ", {"IOS_DISTRIBUTION_PASSWORD": "hidden"}), \
                patch("release.subprocess.run") as run, self.assertRaises(SystemExit) as failure:
            run.return_value = Mock(returncode=65, stdout=b"Provisioning profile hidden does not match")
            release.run("xcodebuild", "archive", "hidden")
        self.assertIn("provisioning profiles", str(failure.exception))
        self.assertNotIn("hidden", str(failure.exception))
        self.assertNotIn("IOS_DISTRIBUTION_PASSWORD", run.call_args.kwargs["env"])


class BetaPromotionTests(unittest.TestCase):
    apps = [{"id": "app"}]
    groups = [
        {"id": "int", "attributes": {"name": "OrbiPin Internal", "isInternalGroup": True}},
        {"id": "ext", "attributes": {"name": "Public Beta", "isInternalGroup": False}},
    ]
    builds = [{"id": "tested"}]

    def test_promotes_tested_build_sets_notes_and_submits_beta_review(self):
        api = Mock(side_effect=[
            self.apps, self.groups, self.builds,
            [{"id": "loc-en", "attributes": {"locale": "en-US"}}],
            None, None, [], None, None, None,
        ])
        release.promote_beta(api, "1.0", "19", "Public Beta",
                             {"en-US": "Try timers", "zh-Hans": "试用专注计时"})
        filters = {
            "app": "app", "version": "19", "processingState": "VALID", "expired": "false",
            "buildAudienceType": "APP_STORE_ELIGIBLE",
            "preReleaseVersion.version": "1.0", "preReleaseVersion.platform": "IOS",
        }
        self.assertEqual(api.call_args_list, [
            call("GET", "apps", filters={"bundleId": "com.orbipin.app"}),
            call("GET", "betaGroups", filters={"app": "app"}),
            call("GET", "builds", filters=filters),
            call("GET", "builds/tested/betaBuildLocalizations"),
            call("PATCH", "betaBuildLocalizations/loc-en", data={
                "type": "betaBuildLocalizations", "id": "loc-en",
                "attributes": {"whatsNew": "Try timers"},
            }),
            call("POST", "betaBuildLocalizations", data={
                "type": "betaBuildLocalizations",
                "attributes": {"locale": "zh-Hans", "whatsNew": "试用专注计时"},
                "relationships": {"build": {"data": {"type": "builds", "id": "tested"}}},
            }),
            call("GET", "builds", filters=filters | {"betaGroups": "ext"}),
            call("POST", "betaGroups/ext/relationships/builds", data=[{"type": "builds", "id": "tested"}]),
            call("GET", "builds/tested/betaAppReviewSubmission", optional=True),
            call("POST", "betaAppReviewSubmissions", data={
                "type": "betaAppReviewSubmissions",
                "relationships": {"build": {"data": {"type": "builds", "id": "tested"}}},
            }),
        ])

    def test_skips_duplicate_assignment_and_existing_review(self):
        api = Mock(side_effect=[
            self.apps, self.groups, self.builds, self.builds,
            {"id": "sub", "attributes": {"betaReviewState": "APPROVED"}},
        ])
        release.promote_beta(api, "1.0", "19", "Public Beta")
        self.assertEqual([c.args[0] for c in api.call_args_list], ["GET", "GET", "GET", "GET", "GET"])

    def test_rejects_internal_group_or_rejected_beta_review(self):
        api = Mock(side_effect=[self.apps, self.groups])
        with self.assertRaisesRegex(SystemExit, "external group"):
            release.promote_beta(api, "1.0", "19", "OrbiPin Internal")

        api = Mock(side_effect=[
            self.apps, self.groups, self.builds, self.builds,
            {"id": "sub", "attributes": {"betaReviewState": "REJECTED"}},
        ])
        with self.assertRaisesRegex(SystemExit, "rejected"):
            release.promote_beta(api, "1.0", "19", "Public Beta")

    def test_dispatch_beta_requires_explicit_version_and_forwards_group_and_notes(self):
        env = {"GITHUB_ACTIONS": "true", "GITHUB_REF": "refs/heads/main",
               "GITHUB_REPOSITORY": "oines/orbipin",
               "GITHUB_EVENT_NAME": "workflow_dispatch", "VERSION": "1.0", "BUILD": "19",
               "BETA_GROUP": "Early Testers", "WHATS_NEW_EN": "Hello", "WHATS_NEW_ZH": "你好",
               "ASC_KEY_ID": "A" * 10, "ASC_ISSUER_ID": "B" * 36, "ASC_KEY_P8_BASE64": "YQ=="}
        with patch.dict("os.environ", env, clear=True), patch.object(release, "apple_api") as api, \
                patch.object(release, "promote_beta") as promote:
            release.main("beta")
            promote.assert_called_once_with(
                api.return_value, "1.0", "19", "Early Testers", {"en-US": "Hello", "zh-Hans": "你好"}
            )
        with patch.dict("os.environ", env | {"VERSION": ""}, clear=True), \
                self.assertRaisesRegex(SystemExit, "VERSION"):
            release.main("beta")


class SigningExpiryTests(unittest.TestCase):
    def test_check_expiry_warns_near_expiry_and_rejects_expired(self):
        now = datetime(2026, 12, 21, 12, 0, tzinfo=timezone.utc)
        out = StringIO()
        with redirect_stdout(out):
            release.check_expiry("Profile", now + timedelta(days=60), now=now)
        self.assertEqual(out.getvalue(), "")

        out = StringIO()
        with redirect_stdout(out):
            release.check_expiry("Profile", (now + timedelta(days=10)).replace(tzinfo=None), now=now)
        self.assertIn("::warning::Profile expires in 10 days (2026-12-31)", out.getvalue())

        with self.assertRaisesRegex(SystemExit, "expired on 2026-12-20"):
            release.check_expiry("Profile", now - timedelta(days=1), now=now)

    def test_check_certificate_expiry_parses_openssl_enddate(self):
        now = datetime(2026, 12, 21, 12, 0, tzinfo=timezone.utc)
        out = StringIO()
        with patch.object(release, "run", return_value=b"notAfter=Jan  5 12:00:00 2027 GMT"), redirect_stdout(out):
            release.check_certificate_expiry(b"PEM", now=now)
        self.assertIn("::warning::Apple Distribution certificate expires in 15 days (2027-01-05)", out.getvalue())


if __name__ == "__main__":
    unittest.main()
