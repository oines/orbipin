"""Only named numeric aggregates may leave the private daily import directory."""

GROUPS = {
    "discovery": "impressions page_views",
    "downloads": (
        "downloads redownloads source_search source_browse source_app source_web source_other "
        "region_us region_cn region_hk region_tw region_jp region_other"
    ),
    "installs": "installs deletions",
    "sessions": "sessions",
    "crashes": "crashes",
    "stability": "crashes_per_1k",
    "state": "active_paid monthly annual annual_share monthly_share auto_renew_off trials billing_issues",
    "events": "new_paid renewals voluntary_churn involuntary_churn",
    "purchases": "gross proceeds refunds",
    "finance": "mrr arr settled cost profit margin unit_cost active_users ltv ended_accounts ended_proceeds",
    "funnel": (
        "paid_accounts new_payers cancellations expirations renewal_due renewed renewal_rate "
        "starting_paid lost_paid churn_rate free_eligible converted paid_rate limit_reached limit_converted limit_conversion"
    ),
    "plans": (
        "free_d7 paid_d7 free_d30 paid_d30 free_d7_base paid_d7_base free_d30_base paid_d30_base "
        "free_d7_active paid_d7_active free_d30_active paid_d30_active free_cpu_seconds paid_cpu_seconds "
        "paid_cpu_share free_bytes paid_bytes paid_traffic_share"
    ),
}
NAMES = " ".join(GROUPS.values())
_BUSINESS_FIELDS = frozenset(NAMES.split())
_BUSINESS_SIGNED = frozenset("gross proceeds settled profit margin ltv ended_proceeds".split())
_BUSINESS_DECIMAL = frozenset("mrr arr cost unit_cost free_cpu_seconds paid_cpu_seconds crashes_per_1k".split())
_BUSINESS_FRACTIONS = frozenset(
    "annual_share monthly_share renewal_rate churn_rate paid_rate limit_conversion "
    "free_d7 paid_d7 free_d30 paid_d30 paid_cpu_share paid_traffic_share".split()
)


def valid_business(key, value):
    if key not in _BUSINESS_FIELDS or type(value) not in (float, int) or not abs(value) < 2**53:
        return False
    if key in _BUSINESS_FRACTIONS:
        return 0 <= value <= 1
    if key in _BUSINESS_SIGNED:
        return key != "margin" or value <= 1
    return value >= 0 and (key in _BUSINESS_DECIMAL or type(value) is int)
