#!/usr/bin/env python3
"""Reduce daily App Store Connect Analytics segments or private aggregates locally."""

import argparse
import csv
import datetime as dt
from decimal import Decimal, InvalidOperation
import gzip
import json
from pathlib import Path
import re
import shlex
import subprocess

from save_business import GROUPS, check_numbers, save

HERE = Path(__file__).resolve().parent

# Sum additive measurements, never Apple’s per-dimension "Unique" values.
COLUMNS = {
    "discovery": "Event|Counts",
    "downloads": "Download Type|Source Type|Territory|Counts",
    "installs": "Event|Counts",
    "sessions": "Sessions",
    "crashes": "Crashes",
    "state": "State Metric|Subscription Duration|Auto-Renew Status|Counts",
    "events": "Event Grouping|Event Sub Type|Counts",
    "purchases": "Purchases|Sales in USD|Proceeds in USD",
}
CHANNELS = {
    "app store search": "search",
    "app store browse": "browse",
    "app referrer": "app",
    "web referrer": "web",
}


def norm(value):
    return " ".join(value.casefold().split())


def amount(value):
    if not re.fullmatch(r"-?[0-9]{1,12}(?:\.[0-9]{1,12})?", value):
        raise ValueError("invalid USD amount")
    return Decimal(value)


def add_ratio(out, key, numerator, denominator):
    if denominator:
        out[key] = numerator / denominator


def add_state(out, row, n):
    state = norm(row["State Metric"])
    if state == "free trials":
        out["trials"] += n
    elif state in ("billing retry", "grace period", "suspended"):
        out["billing_issues"] += n
    elif state in ("full price", "paid offers", "preserved price", "contingent price"):
        out["active_paid"] += n
        term = norm(row["Subscription Duration"])
        if term in ("1 month", "monthly", "p1m"):
            out["monthly"] += n
        elif term in ("1 year", "annual", "p1y"):
            out["annual"] += n
        elif term not in ("1 week", "2 months", "3 months", "6 months", "p1w", "p2m", "p3m", "p6m"):
            raise ValueError("unknown subscription duration")
        renewal = norm(row["Auto-Renew Status"])
        if renewal == "auto-renew off":
            out["auto_renew_off"] += n
        elif renewal != "auto-renew on":
            raise ValueError("unknown auto-renew status")
    elif state not in ("voluntarily churned", "involuntarily churned"):
        raise ValueError("unknown subscription state")


def add_row(kind, out, row):
    if kind == "purchases":
        sales = amount(row["Sales in USD"])
        proceeds = amount(row["Proceeds in USD"])
        purchases = int(row["Purchases"])
        out["gross"] += sales
        out["proceeds"] += proceeds
        # Negative units are full refunds. Zero units can indicate partial refunds.
        out["refunds"] += max(0, -purchases)
        return
    key = kind.title() if kind in ("sessions", "crashes") else "Counts"
    n = int(row[key])
    if not 0 <= n < 2**53:
        raise ValueError("invalid count")
    if kind in ("sessions", "crashes"):
        out[kind] += n
    elif kind == "downloads":
        event = norm(row["Download Type"])
        if event == "first-time download":
            out["downloads"] += n
            channel = CHANNELS.get(norm(row["Source Type"]), "other")
            out["source_" + channel] += n
            region = norm(row["Territory"])
            out["region_" + (region if region in ("us", "cn", "hk", "tw", "jp") else "other")] += n
        elif event == "redownload":
            out["redownloads"] += n
        elif event not in ("manual update", "auto-update", "restore"):
            raise ValueError("unknown download type")
    elif kind == "discovery":
        event = norm(row["Event"])
        if event == "impression":
            out["impressions"] += n
        elif event == "page view":
            out["page_views"] += n
        elif event != "tap":
            raise ValueError("unknown discovery event")
    elif kind == "installs":
        out[{"install": "installs", "delete": "deletions"}[norm(row["Event"])]] += n
    elif kind == "state":
        add_state(out, row, n)
    elif kind == "events":
        group = norm(row["Event Grouping"])
        subtype = norm(row["Event Sub Type"])
        if group == "paid subscription starts" or subtype == "paid offer starts" or (
            group == "paid subscriptions from offers" and subtype.endswith(" from free trial")
        ):
            out["new_paid"] += n
        elif group == "renewals" or subtype == "paid offer renewals":
            out["renewals"] += n
        elif group in ("voluntary churn", "involuntary churn") and "free trial" not in subtype:
            out[group.replace(" ", "_")] += n


def reduce_apple(kind, paths, day, app_id):
    out = dict.fromkeys(GROUPS[kind].split(), 0)
    date_key = "Event Date" if kind == "events" else "Date"
    required = {"App Apple Identifier", date_key, *COLUMNS[kind].split("|")}
    matched = False
    seen = set()
    for path in paths:
        stat = path.stat()
        file_id = (stat.st_dev, stat.st_ino)
        if not path.is_file() or file_id in seen:
            raise ValueError("expected distinct report segments")
        seen.add(file_id)
        opener = gzip.open if path.suffix == ".gz" else open
        with opener(path, "rt", encoding="utf-8-sig", newline="") as f:
            rows = csv.DictReader(f, delimiter="\t", strict=True)
            columns = rows.fieldnames or []
            if not required.issubset(columns) or len(set(columns)) != len(columns):
                raise ValueError("wrong report or duplicate header")
            for row in rows:
                if None in row or None in row.values() or row["App Apple Identifier"] != app_id:
                    raise ValueError("inconsistent App Apple Identifier or malformed row")
                if dt.date.fromisoformat(row[date_key]) == day:
                    matched = True
                    add_row(kind, out, row)
    if not matched:
        raise ValueError("no data for selected day")
    if kind == "state":
        for k in ("annual", "monthly"):
            out.pop(k + "_share")
            add_ratio(out, k + "_share", out[k], out["active_paid"])
    elif kind == "purchases":
        for key in ("gross", "proceeds"):
            out[key] = float(out[key])
    check_numbers(out, set(GROUPS[kind].split()))
    return out


def pair(data, out, name, part, base):
    if {part, base} & data.keys():
        if not {part, base} <= data.keys() or data[part] > data[base]:
            raise ValueError("missing or inconsistent cohort")
        add_ratio(out, name, data[part], data[base])


def unique_keys(pairs):
    data = dict(pairs)
    if len(data) != len(pairs):
        raise ValueError("duplicate key")
    return data


def internal(path, day, app_id):
    if not path.is_file() or path.stat().st_size > 65536:
        raise ValueError("invalid aggregate file")
    doc = json.loads(path.read_bytes(), object_pairs_hook=unique_keys)
    if not isinstance(doc, dict) or doc.keys() != {"app_id", "day", "currency", "metrics"} or (
        doc["app_id"] != app_id or doc["day"] != day.isoformat() or doc["currency"] != "USD"
    ):
        raise ValueError("wrong scope, date, or currency")
    raw = doc["metrics"]
    money = {"monthly_recurring", "annual_recurring", "settled", "cost", "ended_proceeds"}
    ratios = {
        "paid_rate": ("converted", "free_eligible"),
        "limit_conversion": ("limit_converted", "limit_reached"),
        "renewal_rate": ("renewed", "renewal_due"),
        "churn_rate": ("lost_paid", "starting_paid"),
    }
    funnel = set(GROUPS["funnel"].split()) - ratios.keys()
    retention = {k: (k + "_active", k + "_base") for k in ("free_d7", "paid_d7", "free_d30", "paid_d30")}
    usage = {"free_cpu_seconds", "paid_cpu_seconds", "free_bytes", "paid_bytes"}
    check_numbers(raw, money | funnel | usage | {"active_users", "ended_accounts"} |
                  {field for cols in retention.values() for field in cols}, raw=True)
    for key, value in raw.items():
        if key not in money and not key.endswith("_seconds") and type(value) is not int:
            raise ValueError("expected an integer")
        if key not in ("settled", "ended_proceeds") and value < 0:
            raise ValueError("negative input")

    updates = {}
    if money & raw.keys() or {"active_users", "ended_accounts"} & raw.keys():
        out = updates["finance"] = {
            k: raw[k] for k in ("settled", "cost", "active_users", "ended_accounts", "ended_proceeds") if k in raw
        }
        if {"monthly_recurring", "annual_recurring"} & raw.keys():
            arr = 12 * Decimal(str(raw["monthly_recurring"])) + Decimal(str(raw["annual_recurring"]))
            out.update(mrr=float(arr / 12), arr=float(arr))
        if "settled" in raw and "cost" in raw:
            out["profit"] = float(Decimal(str(raw["settled"])) - Decimal(str(raw["cost"])))
            if raw["settled"] > 0:
                out["margin"] = out["profit"] / raw["settled"]
        if "active_users" in raw:
            add_ratio(out, "unit_cost", raw["cost"], raw["active_users"])
        if {"ended_accounts", "ended_proceeds"} & raw.keys():
            if not raw["ended_accounts"] and raw["ended_proceeds"]:
                raise ValueError("proceeds without ended accounts")
            add_ratio(out, "ltv", raw["ended_proceeds"], raw["ended_accounts"])
    if funnel & raw.keys():
        out = updates["funnel"] = {k: raw[k] for k in funnel & raw.keys()}
        for key, cols in ratios.items():
            pair(raw, out, key, *cols)
    plans = {k: raw[k] for k in (usage | {col for cols in retention.values() for col in cols}) & raw.keys()}
    for key, cols in retention.items():
        pair(raw, plans, key, *cols)
    for key, unit in (("paid_cpu_share", "cpu_seconds"), ("paid_traffic_share", "bytes")):
        free, paid = "free_" + unit, "paid_" + unit
        if {free, paid} & raw.keys():
            add_ratio(plans, key, raw[paid], raw[paid] + raw[free])
    if plans:
        updates["plans"] = plans
    if not updates:
        raise ValueError("empty metrics")
    for group, values in updates.items():
        check_numbers(values, set(GROUPS[group].split()))
    return updates


def publish(host, app_id, day, updates):
    """Use the same locked writer on the primary. Only numeric data travels on stdin."""
    if not host or host.startswith("-") or any(c.isspace() for c in host):
        raise ValueError("invalid host")
    script = (HERE / "save_business.py").read_text(encoding="utf8") + """
import sys
updates = json.load(sys.stdin)
save(Path('/var/lib/orbipin-stats/business'), sys.argv[1], dt.date.fromisoformat(sys.argv[2]), updates)
"""
    script = (HERE.parent / "analytics" / "business_fields.py").read_text(encoding="utf8") + "\n" + script
    args = [
        "ssh", "-T", "-o", "BatchMode=yes", "-o", "StrictHostKeyChecking=yes", "-o", "ForwardAgent=no",
        "-o", "ClearAllForwardings=yes", "-o", "ConnectTimeout=12", host,
        "python3 -I -B -c " + shlex.quote(script) + " " + shlex.quote(app_id) + " " + day.isoformat(),
    ]
    subprocess.run(args, input=json.dumps(updates, allow_nan=False).encode(), timeout=40, check=True)


def main(args=None):
    p = argparse.ArgumentParser(description="按日导入 Apple Analytics 报表和可选的自有汇总。仅接受最近 30 个完整 UTC 日。")
    p.add_argument("--date", type=dt.date.fromisoformat, required=True, metavar="YYYY-MM-DD")
    p.add_argument("--app-id", required=True, help="App Apple Identifier 数字编号")
    target = p.add_mutually_exclusive_group(required=True)
    target.add_argument("--output", type=Path, help="写到本地私有目录，供检查")
    target.add_argument("--ssh-host", help="写入已核实的服务器统计目录")
    for kind in COLUMNS:
        p.add_argument("--" + kind, type=Path, nargs="+", metavar="TSV[.gz]", action="extend")
    p.add_argument("--internal", type=Path, metavar="JSON", help="同一天的自有汇总，美元口径")
    opts = p.parse_args(args)
    if not re.fullmatch(r"[1-9][0-9]{0,18}", opts.app_id):
        p.error("请提供数字 App Apple Identifier")
    updates = {}
    what = "汇总"
    try:
        for what in COLUMNS:
            paths = getattr(opts, what)
            if paths:
                updates[what] = reduce_apple(what, paths, opts.date, opts.app_id)
        if opts.internal:
            what = "internal"
            updates.update(internal(opts.internal, opts.date, opts.app_id))
        if not updates:
            p.error("请至少提供一项报表")
        what = "归档"
        if opts.output:
            save(opts.output, opts.app_id, opts.date, updates)
        else:
            publish(opts.ssh_host, opts.app_id, opts.date, updates)
    except (KeyError, TypeError, ValueError, OSError, EOFError, InvalidOperation, csv.Error,
            subprocess.SubprocessError):
        # A source file or bad field may be confidential. Do not log rows or paths.
        p.error(f"{what} 失败，请核对日期、应用编号、字段、数值、输入文件及目标权限。")
    print(f"{opts.date} UTC · 已更新 {', '.join(sorted(updates))}")


if __name__ == "__main__":
    main()
