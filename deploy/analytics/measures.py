"""Derive chart values at one grain. Keep a missing source distinct from a measured zero."""

import datetime as dt
from collect import DAILY, DAY, FIELDS, GROUPS, STOCK, checked, extras, utc


def divide(a, b):
    return a / b if a is not None and b else None


def metrics(raw):
    result = dict(extras(raw))
    for path, names in FIELDS.items():
        for field in names.split():
            key = path + "." + field
            result[path.split(".")[-1] + "." + field] = checked(key, raw[key])
    created = result["activation.first_card_within_24h"]
    eligible = result["activation.observed_for_24h"]
    if created > eligible:
        raise ValueError("inconsistent counts")
    result["activation.ratio"] = divide(created, eligible)
    for group, good in [("jobs.", "done"), ("apns_attempts.", "accepted")]:
        result[group + "ratio"] = divide(
            result[group + good], result[group + good] + result[group + "failed"]
        )
    for k in ("cpu", "memory_peak", "disk_peak"):
        result["ops." + k] = divide(result.get("ops." + k + "_permille"), 1000)
    for k, a, b in (
        ("fetch_failure_ratio", "fetch_failed", "fetch_attempts"),
        ("http_error_ratio", "http_5xx", "http_requests"),
    ):
        result["ops." + k] = divide(result.get("ops." + a), result.get("ops." + b))
    result["ops.coverage"] = divide(result.get("ops.sample_seconds"), 86400)
    if "product.observed_days" in result:
        product(result)
    return result


def product(result):
    p = {k[8:]: v for k, v in result.items() if k.startswith("product.")}
    p["accounts"] = result["accounts.signed_in"]
    # Go encodes counts sparsely. Only expand observed windows.
    for k in STOCK | DAILY:
        p.setdefault(k, 0)
    for span, keys in (
        (1, DAILY),
        (7, ("wau", "auto_week", "active_and_auto")),
        (14, ("prev_wau", "lost", "auto_prev", "auto_both")),
        (30, ("mau", "returning")),
    ):
        if p["observed_days"] < span:
            for key in keys:
                p[key] = None
    if not p["resource_accounts"]:
        for key in ("script_ms", "top_script_ms", "fetches", "attempts", "response_bytes"):
            p[key] = None
    p["agent_attempts"] = (p["agent_create_failed"] or 0) + (p["create_agent"] or 0)
    p["action_total"] = (p["job_action"] or 0) + (p["action_failed"] or 0)
    for k, a, b in [
        ("avg_programs", "programs", "accounts"),
        ("avg_cards", "active_cards", "accounts"),
        ("avg_agents", "agents", "accounts"),
        ("enabled_rate", "enabled_programs", "programs"),
        ("multi_rate", "multi_device", "accounts"),
        ("avg_age", "age_days", "active_cards"),
        ("avg_life_ms", "program_life_ms", "program_deleted"),
        ("avg_live_ms", "live_duration", "live_end"),
        ("action_rate", "job_action", "action_total"),
        ("agent_created_ratio", "create_agent", "agent_attempts"),
        ("first_day_agent", "day1_create_agent", "mature"),
        ("first_day_example", "day1_create_example", "mature"),
        ("first_day_output", "day1_output", "mature"),
        ("agent_output_rate", "agent_ready_output", "agent_ready"),
        ("top_share", "top_script_ms", "script_ms"),
        ("avg_script_ms", "script_ms", "resource_accounts"),
        ("avg_fetch_bytes", "response_bytes", "resource_accounts"),
        ("unchanged_day_ratio", "unchanged_day", "active_cards"),
        ("unchanged_week_ratio", "unchanged_week", "active_cards"),
        ("attrition", "lost", "prev_wau"),
        ("auto_repeat", "auto_both", "auto_prev"),
    ]:
        p[k] = divide(p.get(a), p.get(b))
    p["disabled_programs"] = p["programs"] - p["enabled_programs"]
    p["disabled_rate"] = divide(p["disabled_programs"], p["programs"])
    p["growth"] = divide(p["new_week"] - p["new_prev_week"], p["new_prev_week"])
    for n in (1, 7, 14, 30):
        key = f"d{n}_"
        for a, b in (("active", "base"), ("auto", "base"), ("retained", "eligible"), ("served", "eligible")):
            p[key + a + "_ratio"] = divide(p[key + a], p[key + b])
    result.update({"product." + k: v for k, v in p.items()})


class Snapshot:
    def __init__(self, report):
        self.now = utc(report["as_of"])
        self.current = metrics(report["now"])
        today = self.now.replace(hour=0, minute=0, second=0, microsecond=0)
        self.days = [today - i * DAY for i in range(30, 0, -1)]
        self.history = {}
        self.dates = {}

        def days(rows):
            seen = set()
            for date, raw in rows:
                day = dt.datetime.combine(dt.date.fromisoformat(date), dt.time(), tzinfo=dt.timezone.utc)
                if day in seen or day not in self.days:
                    raise ValueError("invalid date")
                seen.add(day)
                yield day, raw

        for day, raw in days(report["days"]):
            self.history[day] = metrics(raw)
        self.collected = len(self.history)
        for day, raw in sorted(days(report.get("imports", []))):
            daily = self.history.setdefault(day, {})
            fields = dict(extras(raw))
            for group, names in GROUPS.items():
                values = {k: fields[k] for k in ("business." + name for name in names.split()) if k in fields}
                if not values:
                    continue
                if group == "downloads":
                    values["business.signups_per_download"] = divide(
                        daily.get("window.new_accounts"), values.get("business.downloads")
                    )
                daily.update(values)
                for key in names.split():
                    self.current.pop("business." + key, None)
                self.current.update(values)
                self.dates[group] = day.date().isoformat()
