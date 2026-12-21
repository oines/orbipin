from contextlib import redirect_stdout
from io import StringIO
import os
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

import check


class MonitorTest(unittest.TestCase):
    def test_debounce_recovery_and_reminders(self):
        state = {}
        self.assertFalse(check.update(state, {"disk"}, 0)["alert"])
        check.update(state, set(), 60)
        check.update(state, {"disk"}, 120)
        self.assertFalse(check.update(state, {"disk"}, 180)["alert"])
        self.assertEqual(["disk"], check.update(state, {"disk"}, 240)["alert"])
        self.assertFalse(check.update(state, {"disk"}, 300)["alert"])
        self.assertEqual(["disk"], check.update(state, {"disk"}, 240 + 21600)["alert"])
        self.assertFalse(check.update(state, set(), 50000)["recovered"])
        self.assertEqual(["disk"], check.update(state, set(), 50060)["recovered"])
        self.assertEqual({}, state)

    @patch.object(check.HTTP, "open")
    def test_api_failure_does_not_copy_detail(self, request):
        response = request.return_value
        response.headers = {"Cache-Control": "private, no-store"}
        response.status = 503
        response.read.return_value = b'{"ok":false,"failed":["database","hidden"]}'
        self.assertEqual({"database"}, check.check_api(check.LOCAL))
        self.assertEqual({"https"}, check.check_api(check.PUBLIC))
        response.status = 200
        response.read.return_value = b'{"ok":true}'
        self.assertEqual(set(), check.check_api(check.LOCAL))
        response.headers = {}
        self.assertEqual({"https"}, check.check_api(check.PUBLIC))
        request.side_effect = TimeoutError()
        self.assertEqual({"readiness"}, check.check_api(check.LOCAL))

    @patch.object(check.HTTP, "open")
    @patch.object(check, "collect", return_value={"sandbox", "hidden"})
    def test_default_local_only_state_persists(self, _collect, request):
        out = StringIO()
        with tempfile.TemporaryDirectory() as tmp, patch.dict(
                os.environ, {"STATE_DIRECTORY": tmp, "CREDENTIALS_DIRECTORY": tmp}
        ), redirect_stdout(out):
            for _ in range(5):
                check.main()
            request.assert_not_called()
            self.assertEqual(1, len(out.getvalue().splitlines()))
            self.assertNotIn("hidden", out.getvalue())
            self.assertIn("sandbox", out.getvalue())

    @patch.object(check.HTTP, "open")
    def test_webhook_redaction_and_safety(self, request):
        out = StringIO()
        with tempfile.TemporaryDirectory() as tmp, patch.dict(
                os.environ, {"CREDENTIALS_DIRECTORY": tmp}
        ), redirect_stdout(out):
            target = Path(tmp) / "monitor_webhook"
            target.write_text("http://example.test/private")
            check.notify({})
            request.assert_not_called()
            target.write_text("https://example.test/private")
            request.side_effect = OSError("private")
            check.notify({})
            request.assert_called_once()
            self.assertNotIn("private", out.getvalue())
            self.assertIsNone(check.NoRedirect().redirect_request("other"))

    @patch.object(check, "check_api", return_value=set())
    @patch.object(check.shutil, "disk_usage", return_value=(25 << 30, 24 << 30, 1 << 30))
    @patch.object(check.subprocess, "run", side_effect=TimeoutError)
    @patch.object(Path, "read_text", return_value="MemAvailable: 65535 kB")
    def test_low_host_resources_and_service_failure(self, *_):
        self.assertEqual({"disk", "memory", *check.UNITS}, check.collect())

    @patch.object(check, "check_api", return_value=set())
    @patch.object(check.shutil, "disk_usage", return_value=(25 << 30, 5 << 30, 20 << 30))
    @patch.object(Path, "read_text", return_value="MemAvailable: 524288 kB")
    def test_failed_backup_units_surface_as_alerts(self, *_):
        def fake_systemctl(args, **_kwargs):
            unit = args[-1]
            if args[1] == "is-active":
                return unittest.mock.Mock(returncode=0)
            return unittest.mock.Mock(returncode=0 if unit == "orbipin-backup" else 1)

        with patch.object(check.subprocess, "run", side_effect=fake_systemctl):
            self.assertEqual({"backup"}, check.collect())
