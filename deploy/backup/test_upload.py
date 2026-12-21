from datetime import datetime, timezone
import hashlib
import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import Mock, patch

import upload


def write_creds(directory, **overrides):
    values = {
        "endpoint": "https://acct.r2.cloudflarestorage.com",
        "bucket": "orbipin-backups",
        "access_key_id": "AKIAEXAMPLEKEY",
        "secret_access_key": "secret-value-never-log",
    } | overrides
    for name, value in values.items():
        if value is not None:
            (directory / f"sync_{name}").write_text(value + "\n", encoding="utf-8")


class BackupUploadTests(unittest.TestCase):
    def test_sigv4_put_request_headers_and_signature_are_deterministic(self):
        with tempfile.TemporaryDirectory() as tmp:
            cred = Path(tmp)
            write_creds(cred, region="auto", prefix="prod/db")
            config = upload.load_config(cred)
        payload = b"age-encrypted-ciphertext"
        digest = hashlib.sha256(payload).hexdigest()
        now = datetime(2026, 12, 21, 2, 10, 0, tzinfo=timezone.utc)
        uri, headers = upload.sign_put(config, "prod/db/orbipin-2026-12-21.dump.age", digest, len(payload), now=now)
        self.assertEqual(uri, "/orbipin-backups/prod/db/orbipin-2026-12-21.dump.age")
        self.assertEqual(headers["Host"], "acct.r2.cloudflarestorage.com")
        self.assertEqual(headers["Content-Length"], str(len(payload)))
        self.assertEqual(headers["x-amz-content-sha256"], digest)
        self.assertEqual(headers["x-amz-date"], "20261221T021000Z")
        self.assertTrue(headers["Authorization"].startswith(
            "AWS4-HMAC-SHA256 Credential=AKIAEXAMPLEKEY/20261221/auto/s3/aws4_request, "
            "SignedHeaders=content-length;content-type;host;x-amz-content-sha256;x-amz-date, Signature="
        ))
        sig = headers["Authorization"].split("Signature=")[1]
        self.assertEqual(len(sig), 64)
        self.assertNotIn("secret-value-never-log", headers["Authorization"])

    def test_sync_uploads_only_valid_new_encrypted_snapshots_and_deduplicates(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            backups, state, cred = root / "backups", root / "state", root / "cred"
            for path in (backups, state, cred):
                path.mkdir()
            write_creds(cred)
            snap1 = backups / "orbipin-2026-12-20.dump.age"
            snap2 = backups / "orbipin-2026-12-21.dump.age"
            snap1.write_bytes(b"cipher-1")
            snap2.write_bytes(b"cipher-2")
            (backups / ".partial.abc").write_bytes(b"ignore")
            (backups / "plaintext.sql").write_bytes(b"ignore")
            (backups / "orbipin-2026-12-19.dump.age").symlink_to(snap1)

            calls = []

            def fake_put(config, path, key, digest, size):
                calls.append((key, path.name, digest, size))

            first = upload.sync(backups, state, cred, uploader=fake_put)
            self.assertEqual(first, ["orbipin-2026-12-20.dump.age", "orbipin-2026-12-21.dump.age"])
            self.assertEqual([c[0] for c in calls], [
                "orbipin/orbipin-2026-12-20.dump.age",
                "orbipin/orbipin-2026-12-21.dump.age",
            ])

            second = upload.sync(backups, state, cred, uploader=fake_put)
            self.assertEqual(second, [])
            self.assertEqual(len(calls), 2)

            # Replacing a snapshot re-uploads it; removing old ones prunes state.
            snap1.unlink()
            snap2.write_bytes(b"cipher-2-updated")
            third = upload.sync(backups, state, cred, uploader=fake_put)
            self.assertEqual(third, ["orbipin-2026-12-21.dump.age"])
            saved = json.loads((state / "uploaded.json").read_text(encoding="utf-8"))
            self.assertEqual(list(saved.keys()), ["orbipin-2026-12-21.dump.age"])

    def test_rejects_insecure_endpoints_and_bad_bucket_names(self):
        for bad in [
            {"endpoint": "http://acct.r2.cloudflarestorage.com"},
            {"endpoint": "https://user:pass@acct.r2.cloudflarestorage.com"},
            {"endpoint": "https://acct.r2.cloudflarestorage.com?foo=bar"},
            {"bucket": "UPPERCASE"},
            {"bucket": "../escape"},
            {"prefix": "../escape"},
        ]:
            with self.subTest(bad), tempfile.TemporaryDirectory() as tmp:
                write_creds(Path(tmp), **bad)
                with self.assertRaises(SystemExit):
                    upload.load_config(Path(tmp))

    def test_put_file_streams_body_and_redacts_secrets_on_failure(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            write_creds(root)
            config = upload.load_config(root)
            snap = root / "orbipin-2026-12-21.dump.age"
            snap.write_bytes(b"encrypted-payload")
            digest, size = upload.sha256_file(snap)

            with patch("upload.http.client.HTTPSConnection") as conn_cls:
                conn = conn_cls.return_value
                conn.getresponse.return_value = Mock(status=200, read=Mock(return_value=b""))
                upload.put_file(config, snap, "orbipin/orbipin-2026-12-21.dump.age", digest, size)
                conn.send.assert_called_once_with(b"encrypted-payload")

            with patch("upload.http.client.HTTPSConnection") as conn_cls:
                conn = conn_cls.return_value
                conn.getresponse.side_effect = OSError("secret-value-never-log")
                with self.assertRaises(SystemExit) as err:
                    upload.put_file(config, snap, "orbipin/orbipin-2026-12-21.dump.age", digest, size)
                self.assertNotIn("secret-value-never-log", str(err.exception))


if __name__ == "__main__":
    unittest.main()
