import unittest

import release


class ReleaseReadinessTest(unittest.TestCase):
    def test_ready_accepts_healthy_and_queue_only_backlog(self):
        self.assertTrue(release.ready(200, b'{"ok":true,"failed":[]}'))
        self.assertTrue(release.ready(503, b'{"ok":false,"failed":["queue"]}'))

    def test_ready_rejects_broken_dependencies(self):
        self.assertFalse(release.ready(503, b'{"ok":false,"failed":["sandbox"]}'))
        self.assertFalse(release.ready(503, b'{"ok":false,"failed":["database"]}'))
        self.assertFalse(release.ready(503, b'{"ok":false,"failed":["scheduler"]}'))
        self.assertFalse(release.ready(503, b'{"ok":false,"failed":["queue","sandbox"]}'))
        self.assertFalse(release.ready(500, b"not-json"))


class BundleTest(unittest.TestCase):
    def test_fixed_paths_permissions_and_incomplete_bundles(self):
        import io
        from pathlib import Path
        import tempfile
        from unittest.mock import patch

        with tempfile.TemporaryDirectory() as tmp:
            src = Path(tmp) / "src"
            for name in release.FILES:
                path = src / name
                path.parent.mkdir(parents=True, exist_ok=True)
                path.write_bytes(name.encode())
            with patch.object(release.sys, "stdout") as output:
                output.buffer = io.BytesIO()
                release.send(src)
                data = output.buffer.getvalue()
            for body in (data[4:], data[:-1], data + b"extra", data[:-1] + b"!"):
                with tempfile.TemporaryDirectory() as stage, patch.object(release.sys, "stdin") as stream:
                    stream.buffer = io.BytesIO(body)
                    with self.assertRaises(ValueError):
                        release.receive(Path(stage))
            with tempfile.TemporaryDirectory() as stage, patch.object(release.sys, "stdin") as stream:
                stream.buffer = io.BytesIO(data)
                release.receive(Path(stage))
                for name in release.FILES:
                    path = Path(stage) / name
                    self.assertEqual(path.read_bytes(), name.encode())
                    self.assertEqual(
                        path.stat().st_mode & 0o777,
                        0o644 if name in release.PREVIEW or name == "config.json" else 0o755,
                    )


if __name__ == "__main__":
    unittest.main()
