"""Archive with the signed-in Xcode account. Upload only on explicit request."""

import argparse
from datetime import date
import fcntl
import os
from pathlib import Path
import plistlib
import re
import subprocess
import tempfile

from release import APP, APPLE, archive_args, check_archive, export_args, require, validate


def check_unused(root, version, build):
    # Also recognize manually named archives from Xcode Organizer on other days.
    for info in root.glob("*/*.xcarchive/Info.plist"):
        props = plistlib.loads(info.read_bytes()).get("ApplicationProperties", {})
        if (props.get("CFBundleIdentifier") == APP and
                props.get("CFBundleShortVersionString") == version and
                props.get("CFBundleVersion") == build):
            raise SystemExit(f"Already archived {version} ({build}): {info.parent}")


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    parser.add_argument("version", help="marketing version, e.g. 1.0")
    parser.add_argument("build", help="new build number")
    parser.add_argument("--team-id", default=os.getenv("ORBIPIN_APPLE_TEAM_ID"))
    parser.add_argument("--upload", action="store_true",
                        help="upload to TestFlight with eligibility for external testing and App Review")
    # Keep older --upload --app-store commands working. All uploads are eligible.
    parser.add_argument("--app-store", action="store_true", help=argparse.SUPPRESS)
    args = parser.parse_args(argv)
    require(not args.app_store or args.upload, "--app-store requires --upload")
    validate(args.version, args.build)
    require(re.fullmatch("[A-Z0-9]{10}", args.team_id or ""), "Set ORBIPIN_APPLE_TEAM_ID or --team-id")
    require(os.getenv("GITHUB_ACTIONS") != "true", "Use the iOS release workflow on GitHub")

    root = Path.home() / "Library/Developer/Xcode/Archives"
    folder = root / date.today().isoformat()
    folder.mkdir(parents=True, exist_ok=True)
    archive = folder / f"OrbiPin {args.version} ({args.build}).xcarchive"
    with (root / ".orbipin.lock").open("a") as lock, tempfile.TemporaryDirectory() as tmp:
        try:
            fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError:
            raise SystemExit("Another local release is running") from None
        require(not archive.exists(), f"Refusing to overwrite {archive}")
        check_unused(root, args.version, args.build)
        directory = Path(tmp)
        command = archive_args(archive, directory, args.team_id, args.version, args.build)
        subprocess.run([*command, "-allowProvisioningUpdates", "CODE_SIGN_STYLE=Automatic",
                        "DEBUG_INFORMATION_FORMAT=dwarf-with-dsym"], cwd=APPLE, check=True)
        check_archive(archive, args.version, args.build)
        for bundle in ("OrbiPin.app", "OrbiPinWidgets.appex"):
            symbols = archive / "dSYMs" / f"{bundle}.dSYM/Contents/Resources/DWARF"
            require((symbols / Path(bundle).stem).is_file(), f"Missing debug symbols for {bundle}")
        print(f"Archived {archive}", flush=True)
        if args.upload:
            command = export_args(archive, directory, args.team_id)
            subprocess.run([*command, "-allowProvisioningUpdates"], cwd=APPLE, check=True)


if __name__ == "__main__":
    main()
