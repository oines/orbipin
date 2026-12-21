import datetime as dt
import gzip
import io
import json
from pathlib import Path
import shlex
import subprocess
import tempfile
import unittest
from contextlib import redirect_stdout, redirect_stderr
from unittest import mock

import business
from save_business import save


class BusinessTest(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        self.output = self.root / "business"
        self.day = dt.datetime.now(dt.timezone.utc).date() - dt.timedelta(days=1)
        self.saved = self.output / (self.day.isoformat() + ".json")
        self.base = ["--date", str(self.day), "--app-id", "1234"]

    def report(self, kind, *rows, segment=0):
        path = self.root / f"{kind}_{segment}.tsv.gz"
        date = "Event Date" if kind == "events" else "Date"
        header = [date, "App Apple Identifier", *business.COLUMNS[kind].split("|"), "Campaign"]
        with gzip.open(path, "wt", encoding="utf-8-sig") as f:
            print(*header, sep="\t", file=f)
            for r in rows:
                print(self.day, "1234", *r, "private-information", sep="\t", file=f)
            print(self.day - dt.timedelta(days=1), "1234", *rows[0], "private-information", sep="\t", file=f)
        return str(path)

    def internal(self, data, **overrides):
        doc = {"day": str(self.day), "currency": "USD", "app_id": "1234", "metrics": data, **overrides}
        path = self.root / "internal.json"
        path.write_text(json.dumps(doc))
        return str(path)

    def run_import(self, *args):
        with redirect_stdout(io.StringIO()), redirect_stderr(io.StringIO()):
            business.main([*self.base, "--output", str(self.output), *args])
        self.assertNotIn("private-information", self.saved.read_text())
        return json.loads(self.saved.read_bytes())

    def test_all_apple_files_and_units(self):
        reports = {
            "discovery": [("Impression", 50), ("Page view", 10), ("Tap", 5)],
            "downloads": [
                ("First-time Download", "App Store search", "US", 3),
                ("First-time download", "App referrer", "CN", 4),
                ("First-time download", "Web referrer", "JP", 3),
                ("First-time Download", "unavailable", "GB", 9),
                ("Redownload", "App Store browse", "CN", 2),
                ("Auto-update", "Web referrer", "GB", 100),
            ],
            "installs": [("Install", 6), ("Delete", 2)],
            "crashes": [(1,)],
            "sessions": [(200,)],
            "state": [
                ("Paid offers", "1 month", "Auto-renew on", 1),
                ("Free trials", "1 month", "Auto-renew off", 5),
                ("Full price", "1 month", "Auto-renew off", 2),
                ("Preserved price", "1 Year", "Auto-renew on", 1),
                ("Grace period", "1 Year", "Auto-renew on", 7),
                ("Involuntarily churned", "1 month", "", 11),
            ],
            "events": [
                ("Paid Subscription Starts", "Full Price Subscription Starts", 7),
                ("Offer Starts", "Paid Offer Starts", 1),
                ("Offer Starts", "Free Trial Starts", 14),
                ("Paid Subscriptions from Offers", "Full Price from Free Trial", 2),
                ("Paid Subscriptions from Offers", "Full Price from Paid Offer", 5),
                ("Renewals", "Full Price Renewals", 2),
                ("Offer Renewals", "Paid Offer Renewals", 1),
                ("Offer Renewals", "Free Trial Renewals", 3),
                ("Voluntary Churn", "Voluntary Churn from Full Price", 2),
                ("Voluntary Churn", "Voluntary Churn from Free Trial", 5),
                ("Involuntary Churn", "Involuntary Churn from Full Price", 3),
            ],
            "purchases": [(10, 40, "35.1"), (-2, -8, "-6.5"), (0, "-0.1", "-0.1")],
        }
        args = [arg for kind, rows in reports.items() for arg in ["--" + kind, self.report(kind, *rows)]]
        row = self.run_import(*args)
        self.assertEqual(row, {
            "impressions": 50, "page_views": 10,
            "downloads": 19, "redownloads": 2,
            "source_search": 3, "source_app": 4, "source_web": 3, "source_other": 9, "source_browse": 0,
            "region_cn": 4, "region_jp": 3, "region_us": 3, "region_other": 9, "region_hk": 0, "region_tw": 0,
            "installs": 6, "deletions": 2,
            "crashes": 1, "sessions": 200, "crashes_per_1k": 5,
            "active_paid": 4, "monthly": 3, "annual": 1, "annual_share": 0.25, "monthly_share": 0.75,
            "auto_renew_off": 2, "trials": 5, "billing_issues": 7,
            "new_paid": 10, "renewals": 3, "voluntary_churn": 2, "involuntary_churn": 3,
            "refunds": 2, "gross": 31.9, "proceeds": 28.5,
        })
        self.assertEqual(row, self.run_import(*args))
        self.assertEqual(self.output.stat().st_mode & 0o777, 0o700)
        self.assertEqual(self.saved.stat().st_mode & 0o777, 0o600)

    def test_business_math_and_no_fabricated_signal(self):
        metrics = {
            "monthly_recurring": 10, "annual_recurring": 120, "settled": 20, "cost": 5,
            "ended_accounts": 3, "ended_proceeds": 30, "active_users": 50,
            "renewal_due": 8, "renewed": 2, "starting_paid": 8, "lost_paid": 1,
            "free_eligible": 10, "converted": 2, "limit_reached": 2, "limit_converted": 1,
            "free_cpu_seconds": 3, "paid_cpu_seconds": 9, "free_bytes": 6, "paid_bytes": 4,
            "free_d7_base": 8, "free_d7_active": 2, "paid_d30_base": 0, "paid_d30_active": 0,
        }
        row = self.run_import("--internal", self.internal(metrics))
        for k, value in {
            "mrr": 20, "arr": 240, "profit": 15, "margin": 0.75, "unit_cost": 0.1, "ltv": 10,
            "renewal_rate": 0.25, "churn_rate": 0.125, "paid_rate": 0.2, "limit_conversion": 0.5,
            "free_d7": 0.25, "paid_cpu_share": 0.75, "paid_traffic_share": 0.4,
        }.items():
            self.assertEqual(row[k], value)
        self.assertFalse({"paid_d30", "sessions", "proceeds"} & row.keys())
        self.assertEqual(row["active_users"], 50)
        self.assertEqual(row["ended_proceeds"], 30)
        self.assertEqual(row["paid_d30_base"], 0)
        self.assertEqual(row["free_d7_active"], 2)
        row = self.run_import("--internal", self.internal({"cost": 6, "settled": -1, "active_users": 0}))
        self.assertEqual(row["profit"], -7)
        self.assertFalse({"mrr", "arr", "margin", "unit_cost"} & row.keys())
        self.assertEqual(row["free_d7"], 0.25)

    def test_late_reports_and_revisions(self):
        first = self.report("crashes", (1,))
        second = self.report("crashes", (2,), segment=1)
        self.assertEqual(self.run_import("--crashes", first, second), {"crashes": 3})
        row = self.run_import("--sessions", self.report("sessions", (50,)))
        self.assertEqual(row["crashes_per_1k"], 60)
        revised = self.run_import("--crashes", second)
        self.assertEqual(revised, {"crashes": 2, "sessions": 50, "crashes_per_1k": 40})
        self.assertEqual(self.run_import("--sessions", self.report("sessions", (0,))), {"crashes": 2, "sessions": 0})

    def test_confidential_bad_inputs_leave_previous_aggregate_untouched(self):
        path = self.report("sessions", (12,))
        self.run_import("--sessions", path)
        old = self.saved.read_bytes()
        wrong_day = self.root / "bad.tsv"
        wrong_day.write_text("Date\tApp Apple Identifier\tSessions\n2020-01-01\t1234\t12\n")
        for options in [
            ["--sessions", path, path], ["--sessions", str(wrong_day)], ["--crashes", path],
            ["--sessions", path, "--app-id", "4567"],
            ["--internal", self.internal({"cost": 3}, currency="CNY")],
        ]:
            with self.assertRaises(SystemExit):
                self.run_import(*options)
        for invalid in [
            {"customer": 1234}, {"renewed": 2}, {"converted": 2, "free_eligible": 1},
            {"cost": -1}, {"cost": float("nan")}, {"paid_accounts": True}, {"monthly_recurring": 1},
            {"paid_accounts": 2**53}, {"paid_bytes": -1, "free_bytes": 3}, {"paid_cpu_seconds": 1},
        ]:
            with self.assertRaises(SystemExit):
                self.run_import("--internal", self.internal(invalid))
        self.assertEqual(old, self.saved.read_bytes())

    def test_rotation_and_remote_command(self):
        save(self.output, "1234", self.day, {"sessions": {"sessions": 0}})
        stale = self.output / f"{self.day - dt.timedelta(days=30)}.json"
        stale.touch()
        current = self.output / f"{self.day - dt.timedelta(days=29)}.json"
        current.touch()
        args = self.base + ["--ssh-host", "admin@host", "--crashes", self.report("crashes", (9,))]
        with mock.patch("business.subprocess.run") as run, redirect_stdout(io.StringIO()):
            business.main(args)
        cmd = run.call_args.args[0]
        self.assertIn("StrictHostKeyChecking=yes", cmd)
        payload = run.call_args.kwargs["input"]
        self.assertEqual(json.loads(payload), {"crashes": {"crashes": 9}})
        # Exercise the actual remote receiver in a local, private directory.
        receiver = shlex.split(cmd[-1])
        receiver[4] = receiver[4].replace("/var/lib/orbipin-stats/business", str(self.output))
        subprocess.run(receiver, input=payload, check=True)
        self.assertEqual(json.loads(self.saved.read_bytes()), {"crashes": 9, "sessions": 0})
        self.assertFalse(stale.exists())
        self.assertTrue(current.exists())
        self.saved.unlink()
        self.saved.symlink_to(current)
        with self.assertRaises(ValueError):
            save(self.output, "1234", self.day, {"sessions": {"sessions": 42}})
        self.assertEqual(current.read_bytes(), b"")

    def test_avoid_cross_app_merges_and_foreign_archives(self):
        self.output.mkdir(mode=0o700)
        unrelated = self.output / "2019-01-01.json"
        unrelated.touch()
        with self.assertRaises(ValueError):
            save(self.output, "1234", self.day, {"crashes": {"crashes": 1}})
        self.assertTrue(unrelated.exists())
        unrelated.unlink()
        save(self.output, "1234", self.day, {"crashes": {"crashes": 1}})
        with self.assertRaises(ValueError):
            save(self.output, "4567", self.day, {"sessions": {"sessions": 33}})
        for bad_group in ({"crashes": {"crashes": -1}}, {"sessions": {"sessions": 0.5}},
                          {"finance": {"cost": -1}}, {"funnel": {"renewal_rate": 1.2}}):
            with self.assertRaises(ValueError):
                save(self.output, "1234", self.day, bad_group)
        self.assertEqual(json.loads(self.saved.read_bytes()), {"crashes": 1})


if __name__ == "__main__":
    unittest.main()
