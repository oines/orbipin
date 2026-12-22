"""Test local signing choices against a fake archive without touching Xcode."""

import os
from pathlib import Path
import plistlib
import tempfile
import unittest
from unittest.mock import patch

import local_release
from release import APP, WIDGET


class LocalReleaseTests(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.home = Path(tmp.name)
        self.root = self.home / "Library/Developer/Xcode/Archives"
        env = patch.dict(os.environ, {"HOME": tmp.name, "ORBIPIN_APPLE_TEAM_ID": "A" * 10}, clear=True)
        env.start()
        self.addCleanup(env.stop)
        run = patch("local_release.subprocess.run", side_effect=self.xcode)
        self.run = run.start()
        self.addCleanup(run.stop)
        self.options = None

    def xcode(self, command, cwd, check):
        self.assertTrue(check)
        self.assertEqual(command[0], "xcodebuild")
        self.assertIn("-allowProvisioningUpdates", command)
        archive = Path(command[command.index("-archivePath") + 1])
        if command[1] == "-exportArchive":
            self.options = plistlib.loads(command[command.index("-exportOptionsPlist") + 1].read_bytes())
            return
        self.assertEqual(command[1], "archive")
        self.assertIn("CODE_SIGN_STYLE=Automatic", command)
        self.assertIn("DEVELOPMENT_TEAM=" + "A" * 10, command)
        self.assertIn("CURRENT_PROJECT_VERSION=2", command)
        self.assertIn("MARKETING_VERSION=1.0", command)
        self.assertEqual(archive.parent.parent, self.root)
        app = archive / "Products/Applications/OrbiPin.app"
        for bundle, path in [(APP, app), (WIDGET, app / "PlugIns/OrbiPinWidgets.appex")]:
            path.mkdir(parents=True)
            (path / "Info.plist").write_bytes(plistlib.dumps({
                "CFBundleIdentifier": bundle, "CFBundleShortVersionString": "1.0", "CFBundleVersion": "2",
            }))
            symbols = archive / "dSYMs" / f"{path.name}.dSYM/Contents/Resources/DWARF"
            symbols.mkdir(parents=True)
            (symbols / path.stem).touch()

    def test_archive_survives_and_duplicate_is_refused(self):
        local_release.main(["1.0", "2"])
        self.assertIsNone(self.options)
        self.assertEqual(len(list(self.root.glob("*/*.xcarchive/dSYMs/*.dSYM"))), 2)
        with self.assertRaisesRegex(SystemExit, "overwrite"):
            local_release.main(["1.0", "2", "--upload"])
        self.run.assert_called_once()

    def check_upload(self, flags):
        local_release.main(["1.0", "2", *flags])
        self.assertEqual(self.run.call_count, 2)
        self.assertEqual(self.options, {
            "destination": "upload", "method": "app-store-connect", "signingStyle": "automatic",
            "teamID": "A" * 10, "testFlightInternalTestingOnly": False,
            "uploadSymbols": True, "manageAppVersionAndBuildNumber": False,
        })

    def test_upload_is_eligible_for_external_testing_and_automatically_signed(self):
        self.check_upload(["--upload"])

    def test_legacy_app_store_flag_has_the_same_export_options(self):
        self.check_upload(["--upload", "--app-store"])

    def test_app_store_requires_explicit_upload_and_full_flag(self):
        with self.assertRaisesRegex(SystemExit, "--app-store requires --upload"):
            local_release.main(["1.0", "2", "--app-store"])
        with patch("sys.stderr"), self.assertRaises(SystemExit):
            local_release.main(["1.0", "2", "--upload", "--app"])
        self.run.assert_not_called()
        self.assertFalse(self.root.exists())

    def test_missing_widget_symbols_block_the_upload(self):
        def incomplete(command, **kwargs):
            self.xcode(command, **kwargs)
            archive = Path(command[command.index("-archivePath") + 1])
            (archive / "dSYMs/OrbiPinWidgets.appex.dSYM/Contents/Resources/DWARF/OrbiPinWidgets").unlink()

        self.run.side_effect = incomplete
        with self.assertRaisesRegex(SystemExit, "Missing debug symbols"):
            local_release.main(["1.0", "2", "--upload"])
        self.run.assert_called_once()

    def test_existing_organizer_archive_on_another_day_is_preserved(self):
        archive = self.root / "2025-05-03/OrbiPin Custom.xcarchive"
        archive.mkdir(parents=True)
        (archive / "Info.plist").write_bytes(plistlib.dumps({"ApplicationProperties": {
            "CFBundleIdentifier": APP, "CFBundleShortVersionString": "1.0", "CFBundleVersion": "2",
        }}))
        with self.assertRaisesRegex(SystemExit, "Already archived"):
            local_release.main(["1.0", "2", "--upload"])
        self.run.assert_not_called()

    def test_bad_inputs_fail_before_xcode(self):
        for args in [["1.0", "2", "--team-id", ""], ["1.0", "../2"], ["latest", "2"]]:
            with self.assertRaises(SystemExit):
                local_release.main(args)
        self.run.assert_not_called()


if __name__ == "__main__":
    unittest.main()
