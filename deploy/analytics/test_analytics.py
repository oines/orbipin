"""Offline checks. Never fetch data or launch services from unit tests."""

import datetime as dt
import json
import tempfile
import unittest
from pathlib import Path

from board import dashboard
from collect import DAY, FIELDS, collect

MIDNIGHT = dt.datetime(2026, 12, 20, tzinfo=dt.timezone.utc)


def empty(until):
    data = {"as_of_utc": until.isoformat()}
    for path, fields in FIELDS.items():
        obj = data
        for key in path.split("."):
            obj = obj.setdefault(key, {})
        obj.update(dict.fromkeys(fields.split(), 0))
    data["window"].update(from_utc=(until - DAY).isoformat(), until_utc=until.isoformat())
    return data


def frame(board, title):
    (panel,) = [p for p in board["panels"] if p["title"].startswith(title)]
    (target,) = panel["targets"]
    assert target["scenarioId"] == "raw_frame"
    (doc,) = json.loads(target["rawFrameContent"])
    return {f["name"]: f["values"] for f in doc["fields"]}


class DashboardTests(unittest.TestCase):
    def setUp(self):
        folder = tempfile.TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        self.root = Path(folder.name)
        self.now = empty(MIDNIGHT + dt.timedelta(hours=7))

    def save(self, doc):
        path = self.root / (doc["window"]["from_utc"][:10] + ".json")
        path.write_text(json.dumps(doc))
        return path

    def test_privacy_boundary(self):
        self.now["accounts"]["unknown"] = "private-value"
        self.now["window"]["jobs"]["error"] = "private-value"
        report = collect(self.root, self.now)
        self.assertNotIn("private-value", json.dumps(report))
        self.now["accounts"]["signed_in"] = "private-value"
        with self.assertRaises(ValueError):
            collect(self.root, self.now)
        report["now"]["accounts.signed_in"] = True
        with self.assertRaises(ValueError):
            dashboard(report)

    def test_skip_is_neither_success_nor_failure(self):
        self.now["window"]["jobs"].update(done=0, failed=1, skipped=8)
        self.now["window"]["apns_attempts"].update(accepted=1, failed=3, skipped=8)
        board = dashboard(collect(self.root, self.now))
        self.assertEqual(frame(board, "首日激活")["激活率"], [None])
        self.assertEqual(frame(board, "任务成功率")["成功率"], [0])
        self.assertEqual(frame(board, "APNs 接受率")["接受率"], [0.25])
        self.assertEqual(frame(board, "队列现状")["待运行"], [0])
        self.assertFalse(board["editable"])

    def test_daily_gaps_and_cutoff(self):
        for days in (0, 2, 29, 30):
            doc = empty(MIDNIGHT - days * DAY)
            doc["window"]["first_card_accounts"] = days
            doc["window"]["jobs"]["failed"] = 1
            self.save(doc)
        board = dashboard(collect(self.root, self.now))
        f = frame(board, "首次登录与发布")
        self.assertEqual(len(f["Time"]), 30)
        self.assertEqual(f["首次发布卡片"], [29] + [None] * 26 + [2, None, 0])
        self.assertEqual(frame(board, "成功率与推送接受率")["任务成功率"][-2:], [None, 0])
        self.assertEqual(frame(board, "成功率与推送接受率")["APNs 接受率"], [None] * 30)

    def test_invalid_report_is_not_zero(self):
        path = self.save(empty(MIDNIGHT))
        path.write_text(json.dumps(empty(MIDNIGHT - DAY)))
        with self.assertRaises(ValueError):
            collect(self.root, self.now)
        path.unlink()
        path.symlink_to(Path(__file__))
        with self.assertRaises(ValueError):
            collect(self.root, self.now)

    def test_dashboards_across_schemas_and_maturity(self):
        from board import dashboards
        from measures import Snapshot

        self.now["product"] = {
            "observed_days": 7,
            "dau": 2,
            "wau": 3,
            "mau": 3,
            "auto_week": 1,
            "d7_eligible": 4,
            "d7_retained": 1,
            "d7_served": 3,
            "os_ios_18": 2,
            "os_ios_17/attacker": 23,
            "name": "secret content",
        }
        self.now["ops"] = {"http_requests": 20, "http_5xx": 3, "cpu_permille": 630, "unknown": "private"}
        self.save(empty(MIDNIGHT))
        report = collect(self.root, self.now)
        boards = dashboards(report)
        self.assertEqual(len({b["uid"] for b in boards}), 6)
        for b in boards:
            self.assertFalse(b["editable"])
            self.assertIn("/d/orbipin-", b["panels"][0]["options"]["content"])
            for panel in b["panels"]:
                if "targets" in panel:
                    self.assertEqual(panel["targets"][0]["scenarioId"], "raw_frame")
        for term in ("secret content", "attacker", "private"):
            self.assertNotIn(term, json.dumps(report))
        s = Snapshot(report)
        self.assertIsNone(s.current["product.mau"])
        self.assertEqual(s.current["product.wau"], 3)
        self.assertEqual(s.current["product.d7_retained_ratio"], 0.25)
        self.assertEqual(s.current["product.d7_served_ratio"], 0.75)
        self.assertIsNone(s.current["product.d30_retained_ratio"])
        self.assertEqual(s.current["ops.cpu"], 0.63)
        self.assertEqual(s.current["ops.http_error_ratio"], 0.15)
        self.assertNotIn("product.dau", s.history[MIDNIGHT - DAY])

    def test_late_imports_keep_source_dates_and_match_denominators(self):
        from measures import Snapshot

        old = empty(MIDNIGHT - DAY)
        old["window"]["new_accounts"] = 2
        self.save(old)
        imp = self.root / "business"
        imp.mkdir()
        (imp / "2026-12-18.json").write_text(
            json.dumps({"downloads": 4, "mrr": 5, "profit": -3, "secret": 123})
        )
        (imp / "2026-12-19.json").write_text(json.dumps({"mrr": 6, "crashes": 3}))
        data = collect(self.root, self.now)
        self.assertNotIn("secret", json.dumps(data))
        s = Snapshot(data)
        self.assertEqual(s.current["business.signups_per_download"], 0.5)
        self.assertEqual(s.current["business.mrr"], 6)
        self.assertEqual(s.dates["downloads"], "2026-12-18")
        self.assertEqual(s.dates["finance"], "2026-12-19")
        self.assertNotIn("business.profit", s.current)
        self.assertEqual(s.history[MIDNIGHT - 2 * DAY]["business.profit"], -3)
        (imp / "2026-12-19.json").write_text('{"renewal_rate":2}')
        with self.assertRaises(ValueError):
            collect(self.root, self.now)
