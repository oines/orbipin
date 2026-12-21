import unittest

import release


class ReleaseReadinessTest(unittest.TestCase):
    def test_switch_keeps_the_old_sandbox_alive_until_the_api_stops(self):
        from pathlib import Path
        from tempfile import TemporaryDirectory
        from unittest.mock import patch

        service = Path(__file__).with_name("orbipin.service").read_text()
        after = [unit for line in service.splitlines() if line.startswith("After=")
                 for unit in line.removeprefix("After=").split()]
        self.assertIn("orbipin-sandbox.service", after)
        with TemporaryDirectory() as tmp:
            root = Path(tmp)
            target = root / "new-release"
            target.mkdir()
            current = root / "current"
            current.symlink_to(root / "previous")
            with (
                patch.object(release, "BASE", root),
                patch.object(release, "CURRENT", current),
                patch.object(release, "systemctl") as systemctl,
                patch.object(release.time, "sleep"),
                patch.object(release.urllib.request, "urlopen") as request,
            ):
                response = request.return_value.__enter__.return_value
                response.status = 200
                response.read.return_value = b'{"ok":true}'
                release.switch(target)
                systemctl.assert_called_once_with("restart", "orbipin.service", "orbipin-sandbox.service")
                self.assertEqual(current.resolve(), target.resolve())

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
