"""Standalone on the server. Transfer only validated aggregate fields."""

import datetime as dt
import json
import re
import subprocess
import sys
from pathlib import Path

# The launcher prepends this allowlist to the program sent to python -I on stdin.
if "GROUPS" not in globals():
    from business_fields import GROUPS, NAMES, valid_business

FIELDS = {
    "accounts": "signed_in issued_agent authenticated_agent authenticated_agent_and_card active_card device_request_24h",
    "activation": "observed_for_24h first_card_within_24h",
    "queue": "jobs_due oldest_job_due_seconds expired_leases pushes_due",
    "window": "new_accounts first_card_accounts successful_job_accounts successful_action_accounts live_activity_registered_accounts",
    "window.jobs": "done failed skipped",
    "window.apns_attempts": "accepted failed skipped",
}
DAY = dt.timedelta(days=1)
OPS = set(
    """
    sample_seconds http_requests http_4xx http_5xx http_429 http_401 http_403 http_p50_ms http_p95_ms http_p99_ms
    script_attempts script_p50_ms script_p95_ms script_p99_ms script_total_ms schedule_starts schedule_p95_ms publish_p95_ms
    fetch_attempts fetch_failed fetch_response_bytes fetch_blocked script_timeouts sandbox_errors sandbox_exits sandbox_oom
    resource_limits script_errors cpu_permille memory_peak_permille disk_peak_permille network_rx_bytes network_tx_bytes
    sandbox_cpu_ms db_bytes
""".split()
)
STOCK = set(
    """
    observed_days programs enabled_programs example_programs agent_programs agents used_agents cards active_cards paused_cards
    widget_cards unchanged_day unchanged_week age_days interval_triggers cron_triggers hook_triggers action_triggers
    has_program has_widgets has_agent devices family_iphone family_ipad family_mac family_other platform_macos platform_ios platform_ipados
    platform_other multi_device multi_recent
    tracked mature day1_create_example day1_create_agent day1_agent_output day1_output agent_ready agent_ready_output
    new_day new_previous new_week new_prev_week
""".split()
)
BINS = ("0", "1", "2", "3", "4_5", "6_10", "11_plus")
STOCK.update(f"{key}_{n}" for key in ("programs", "active_cards", "widget_cards") for n in BINS)
MILESTONES = "agent_issued agent_used create_agent create_manual create_example first_run output agent_run agent_output example_output".split()
STOCK.update("first_" + k for k in MILESTONES)
OPTIONAL = {"p50_" + k for k in MILESTONES}
DIMENSION = re.compile(r"os_(?:ios|ipados|macos|other)_[0-9]{1,2}")
EVENTS = """
    agent_issued agent_used agent_revoked action manual_run edit agent_create_failed example_failed
    create_manual create_agent create_example program_deleted program_life_ms disabled enabled card_deleted output automated
    job_action job_timer job_webhook job_manual job_failed action_failed notification_sent live_start live_end live_duration
    delivery_failed limit_hit
""".split()
DAILY = (
    set(EVENTS)
    | {k + "_accounts" for k in EVENTS}
    | set(
        """
    deleted_accounts affected dau wau mau prev_wau lost returning auto_week auto_prev auto_both active_and_auto
    resource_accounts script_ms attempts fetches response_bytes top_script_ms
""".split()
    )
)
for n in (1, 7, 14, 30):
    DAILY.update(f"d{n}_{k}" for k in "base active auto eligible retained served".split())
BUSINESS = set(NAMES.split())


def utc(value):
    instant = dt.datetime.fromisoformat(value.replace("Z", "+00:00"))
    if instant.utcoffset() != dt.timedelta(0):
        raise ValueError("expected UTC")
    return instant


def checked(key, n):
    if key.startswith("business."):
        if valid_business(key[9:], n):
            return n
    elif type(n) is int and 0 <= n < 2**53:
        return n
    raise ValueError("invalid aggregate")


def extras(source):
    # Keep the same boundary when processing SSH output locally.
    for key, n in source.items():
        group, _, name = key.partition(".")
        if (
            group == "ops"
            and name in OPS
            or group == "business"
            and name in BUSINESS
            or group == "product"
            and (name in STOCK or name in DAILY or name in OPTIONAL or DIMENSION.fullmatch(name))
        ):
            yield key, checked(key, n)


def numbers(report):
    row = {}
    for path, fields in FIELDS.items():
        section = report
        for key in path.split("."):
            section = section[key]
        for key in fields.split():
            row[path + "." + key] = checked(key, section[key])
    for group in ("product", "ops"):
        obj = report.get(group)
        if obj is not None:
            if not isinstance(obj, dict):
                raise ValueError("expected metrics")
            row.update(extras({group + "." + k: v for k, v in obj.items()}))
    return row


def load(path):
    if path.is_symlink() or not path.is_file() or path.stat().st_size > 262144:
        raise ValueError("invalid daily report")
    return json.loads(path.read_bytes())


def collect(directory, latest):
    now = utc(latest["as_of_utc"])
    if utc(latest["window"]["until_utc"]) != now or utc(latest["window"]["from_utc"]) != now - DAY:
        raise ValueError("expected a rolling day")
    history, imports = [], []
    business = directory / "business"
    if business.is_symlink():
        raise ValueError("invalid import directory")
    for age in range(30, 0, -1):
        day = now.replace(hour=0, minute=0, second=0, microsecond=0) - age * DAY
        date = day.date().isoformat()
        path = directory / (date + ".json")
        if path.exists():
            doc = load(path)
            if utc(doc["window"]["from_utc"]) != day or utc(doc["window"]["until_utc"]) != day + DAY:
                raise ValueError("unexpected reporting window")
            history.append([date, numbers(doc)])
        path = business / (date + ".json")
        if path.exists():
            doc = load(path)
            imports.append([date, dict(extras({"business." + k: v for k, v in doc.items()}))])
    return {"as_of": now.isoformat(), "now": numbers(latest), "days": history, "imports": imports}


if __name__ == "__main__":
    binary = "/opt/orbipin/current/orbipin-stats"
    if not Path(binary).is_file():
        binary = "/usr/local/bin/orbipin-stats"  # Pre-bundle rollback
    try:
        result = subprocess.run(
            ["/usr/sbin/runuser", "-u", "orbipin", "--", binary],
            check=True,
            timeout=55,
            capture_output=True,
        )
        print(json.dumps(collect(Path("/var/lib/orbipin-stats"), json.loads(result.stdout)), allow_nan=False))
    except (ValueError, KeyError, TypeError, AttributeError, OSError, subprocess.SubprocessError):
        sys.exit("无法读取 OrbiPin 汇总。请检查统计命令、日报格式和权限。")
