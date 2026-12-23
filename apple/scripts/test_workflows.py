"""Run the actual CI path and gate shell blocks offline in disposable Git repositories."""

import json
import os
from pathlib import Path
import re
import subprocess
import tempfile
import textwrap
import unittest


WORKFLOWS = Path(__file__).resolve().parents[2] / ".github" / "workflows"
CI = (WORKFLOWS / "ci.yml").read_text()
RELEASE = (WORKFLOWS / "apple-release.yml").read_text()


def block_after(marker):
    source = CI.split(marker, 1)[1].split("run: |\n", 1)[1]
    return textwrap.dedent(re.match(r"(?:          .*\n)+", source).group())


class WorkflowTests(unittest.TestCase):
    def test_branch_changes_are_checked_once_on_the_pull_request(self):
        for workflow in (CI, (WORKFLOWS / "preview.yml").read_text()):
            triggers = workflow.split("\non:\n", 1)[1].split("\npermissions:", 1)[0]
            self.assertIn("  pull_request:\n", triggers)
            self.assertIn("  push:\n    branches: [main]\n", triggers)

    def test_main_apple_checks_cannot_block_deploys_or_sign_an_app(self):
        tests = (WORKFLOWS / "apple-checks.yml").read_text()
        self.assertIn("  push:\n    branches: [main]", tests)
        self.assertIn("  workflow_call:", tests)
        self.assertIn("uses: ./.github/workflows/apple-checks.yml", CI)
        for path in ("apple/**", "protocol/**", "!apple/scripts/**", "!apple/store/**"):
            self.assertIn(f"- '{path}'", tests)
        for forbidden in ("secrets.", "environment:", "release.py", "deploy.yml"):
            self.assertNotIn(forbidden, tests)

    def test_release_has_no_push_or_reusable_entry_point(self):
        triggers = RELEASE.split("\non:\n", 1)[1].split("\npermissions:", 1)[0]
        self.assertEqual(re.findall(r"^  (\w+):", triggers, re.MULTILINE), ["workflow_dispatch"])
        self.assertNotIn("uses: ./.github/workflows/apple-release.yml", CI)
        self.assertIn("uses: ./.github/workflows/ci.yml", RELEASE)
        self.assertIn("needs: verify", RELEASE)
        self.assertIn("needs: [changes, secrets, server]", CI.split("\n  deploy:", 1)[1])
        self.assertIn("needs: [changes, secrets, server, apple]", CI.split("\n  gate:", 1)[1])

    def test_testflight_is_the_only_upload_destination(self):
        destinations = RELEASE.split("      destination:", 1)[1].split("      version:", 1)[0]
        self.assertIn("default: testflight", destinations)
        self.assertIn("options: [testflight, beta, appstore]", destinations)
        self.assertIn("release.py testflight --upload-only", RELEASE)
        self.assertIn("release.py testflight --wait-only", RELEASE)

    def test_local_testflight_verification_does_not_upload(self):
        self.assertIn("      verify_only:", RELEASE)
        self.assertIn("!inputs.verify_only", RELEASE.split("\n  testflight:", 1)[1].split("\n  testflight-verify:",1)[0])
        verifier = RELEASE.split("\n  testflight-verify:", 1)[1].split("\n  beta:",1)[0]
        self.assertIn("inputs.verify_only || needs.testflight.result == 'success'", verifier)
        self.assertIn("inputs.destination == 'testflight'", verifier)
        self.assertNotIn("IOS_DISTRIBUTION", verifier)

    def test_scope_of_each_push_and_manual_upload(self):
        script = block_after("- id: paths")
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            output = root / "outputs"
            env = dict(PATH=os.environ["PATH"], HOME=temp, GIT_CONFIG_NOSYSTEM="1", GITHUB_OUTPUT=str(output),
                       GITHUB_REF_NAME="main", GITHUB_EVENT_NAME="push")
            def git(*args):
                return subprocess.check_output(["git", "-c", "user.name=CI", "-c", "user.email=test@example.org", *args],
                                               cwd=root, env=env, text=True, input="").strip()

            git("init", "--quiet")
            base = git("commit-tree", git("write-tree"), "-m", "empty")
            # Only test the shell blocks. No dispatch, network or upload.
            def classify(*files, event="push", before=base):
                git("read-tree", "--empty")
                for filename in files:
                    path = root / filename
                    path.parent.mkdir(exist_ok=True, parents=True)
                    path.touch()
                    git("add", "--", filename)
                head = git("commit-tree", git("write-tree"), "-m", "fixture", "-p", base)
                git("update-ref", "HEAD", head)
                output.write_text("")
                run_env = dict(env, BASE=before, GITHUB_EVENT_NAME=event)
                subprocess.run(["bash", "-ec", script], cwd=root, env=run_env, check=True)
                flags = dict(line.split("=", 1) for line in output.read_text().splitlines())
                self.assertEqual(set(flags), {"go", "hosted", "apple", "tooling"})
                return {key for key, value in flags.items() if value == "true"}

            api = "server/internal/api/hosted.go"
            app = "apple/OrbiPinApp/Sources/AppModel.swift"
            self.assertEqual(classify(api), {"go", "hosted"})
            for path in ("server/internal/preview/paint.go", "deploy/preview/build.sh", "server/cmd/orbipin-check/main.go", "server/cmd/orbipin-stats/main.go"):
                self.assertEqual(classify(path), {"go", "hosted"})
            self.assertEqual(classify("server/internal/api/hosted_test.go"), {"go"})
            self.assertEqual(classify(app), {"tooling"})
            self.assertEqual(classify("apple/ci/generate.sh", event="pull_request"), {"apple", "tooling"})
            self.assertEqual(classify(".github/workflows/apple-checks.yml", event="pull_request"), {"apple", "tooling"})
            self.assertEqual(classify(".github/workflows/apple-checks.yml", event="push"), {"tooling"})
            self.assertEqual(classify(api, app), {"go", "hosted", "tooling"})
            self.assertEqual(classify(api, app, event="pull_request"), {"go", "hosted", "apple", "tooling"})
            self.assertEqual(classify(api, ".github/workflows/ci.yml", ".github/workflows/apple-release.yml",
                                      "apple/README.md", "apple/scripts/release.py"), {"go", "hosted", "tooling"})
            self.assertEqual(classify("apple/store/README.md"), {"tooling"})
            self.assertEqual(classify("docs/notes.md"), set())
            self.assertEqual(classify(api, before="0" * 40), {"go", "tooling"})

    def test_manual_upload_reuses_only_a_passing_main_check_for_this_commit(self):
        script = block_after("- id: paths")
        passed = dict(event="push", head_branch="main", head_sha="abc", conclusion="success")
        with tempfile.TemporaryDirectory() as temp:
            output = Path(temp) / "outputs"
            gh = Path(temp) / "gh"
            gh.write_text('#!/bin/sh\ncat "$RESPONSE"\n')
            gh.chmod(0o755)
            response = Path(temp) / "response"
            env = dict(PATH=temp + os.pathsep + os.environ["PATH"], RESPONSE=str(response),
                       GITHUB_REPOSITORY="oines/orbipin", GITHUB_SHA="abc", GITHUB_OUTPUT=str(output),
                       GITHUB_EVENT_NAME="workflow_dispatch")

            def flags(*runs):
                response.write_text(json.dumps({"workflow_runs": runs}))
                output.write_text("")
                subprocess.run(["bash", "-ec", script], env=env, check=True, capture_output=True)
                return {k for k, v in (line.split("=") for line in output.read_text().splitlines()) if v == "true"}

            self.assertEqual(flags(passed), {"tooling"})
            self.assertEqual(flags(), {"apple", "tooling"})
            for key, value in [("head_sha", "xyz"), ("head_branch", "dev"), ("event", "pull_request"),
                               ("conclusion", None), ("conclusion", "failure")]:
                self.assertEqual(flags(passed | {key: value}, passed), {"apple", "tooling"})
            gh.write_text("#!/bin/sh\nexit 1\n")
            self.assertEqual(flags(passed), {"apple", "tooling"})

    def test_gate_rejects_missing_changes_and_skipped_required_jobs(self):
        script = block_after("name: Verify required checks passed")
        env = dict(CHANGES="success", SECRETS="success", SERVER="success", APPLE="skipped",
                   WANT_SERVER="true", WANT_APPLE="false", TOOLING="false")
        def passes(**overrides):
            return subprocess.run(["bash", "-ec", script], env=env | overrides, capture_output=True).returncode == 0

        self.assertTrue(passes())
        self.assertTrue(passes(SERVER="skipped", WANT_SERVER="false", APPLE="success", WANT_APPLE="true"))
        for override in [
            dict(CHANGES="failure"), dict(SECRETS="cancelled"), dict(SERVER="skipped"),
            dict(WANT_APPLE="true"), dict(WANT_SERVER=""), dict(TOOLING=""), dict(APPLE="failure"),
        ]:
            with self.subTest(override):
                self.assertFalse(passes(**override))

    def test_workflows_isolate_go_caches_and_avoid_slow_intel_macos_runners(self):
        deploy = (WORKFLOWS / "deploy.yml").read_text()
        preview = (WORKFLOWS / "preview.yml").read_text()
        apple_checks = (WORKFLOWS / "apple-checks.yml").read_text()
        store_assets = (WORKFLOWS / "store-assets.yml").read_text()

        # Heavy Xcode workflows must run on Apple Silicon and never use Homebrew XcodeGen.
        for name, content in [
            ("ci.yml", CI), ("apple-checks.yml", apple_checks),
            ("apple-release.yml", RELEASE), ("store-assets.yml", store_assets),
        ]:
            with self.subTest(name):
                self.assertNotIn("macos-26-intel", content)
                self.assertNotIn("brew install xcodegen", content)

        # Go workflows must isolate caches so Preview CLI cannot poison CI / server's -race cache.
        self.assertIn("key: go-server-race-", CI)
        self.assertIn("key: go-deploy-", deploy)
        self.assertIn("key: go-preview-", preview)
        for content in (CI, deploy, preview):
            self.assertIn("cache: false", content)

        # Apple checks use one Apple Silicon macos-26 runner and overlap simulator boot with offline renderer tests.
        self.assertEqual(apple_checks.count("runs-on: macos-26"), 1)
        self.assertLess(apple_checks.index("simctl bootstatus"), apple_checks.index("swift test"))
        self.assertIn("COMPILER_INDEX_STORE_ENABLE=NO", apple_checks)

        # Release uploads run on Apple Silicon; processing wait, beta and appstore run on Ubuntu.
        self.assertIn("runs-on: macos-26", RELEASE.split("\n  testflight:", 1)[1].split("\n  testflight-verify:", 1)[0])
        self.assertIn("--upload-only", RELEASE)
        self.assertIn("--wait-only", RELEASE)
        for job in ("testflight-verify", "beta", "appstore"):
            block = re.search(rf"(?ms)^  {job}:\n(.*?)(?=^  [a-z]|\Z)", RELEASE).group(1)
            self.assertIn("runs-on: ubuntu-24.04", block)


if __name__ == "__main__":
    unittest.main()
