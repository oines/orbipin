"""Read-only service quality and resource panels for the local Grafana snapshot."""


def quality(b):
    b.row("服务质量   ·   近 24 小时")
    b.stats([
        ("任务成功率", "jobs.ratio", "percentunit"),
        ("API 5xx 率", "ops.http_error_ratio", "percentunit"),
        ("外部请求失败率", "ops.fetch_failure_ratio", "percentunit"),
        ("APNs 接受率", "apns_attempts.ratio", "percentunit"),
    ])
    b.note("任务按最终结果统计，脚本按每次尝试统计。APNs 接受请求后设备仍可能延迟或未收到。趋势图按完整 UTC 日展示，缺少样本时留空。")
    b.bars([
        ("任务最终状态", [("成功", "jobs.done"), ("失败", "jobs.failed"), ("跳过", "jobs.skipped")]),
        ("推送请求", [("接受", "apns_attempts.accepted"), ("失败", "apns_attempts.failed"), ("跳过", "apns_attempts.skipped")]),
    ])
    b.stats([
        ("API 请求", "ops.http_requests"),
        ("外部请求", "ops.fetch_attempts"),
        ("外部请求失败", "ops.fetch_failed"),
        ("分钟采集覆盖率", "ops.coverage", "percentunit"),
    ])
    b.plots([
        ("任务与推送", [("任务成功", "jobs.ratio"), ("APNs 接受", "apns_attempts.ratio")], "percentunit"),
        ("请求失败率", [("API 5xx", "ops.http_error_ratio"), ("外部请求", "ops.fetch_failure_ratio")], "percentunit",
         "外部请求失败包括网络错误、HTTP 4xx 或 5xx，以及读取或处理响应失败。"),
    ])

    b.row("延迟   ·   近 24 小时")
    b.stats([
        ("API 响应 P95", "ops.http_p95_ms", "ms"),
        ("脚本耗时 P95", "ops.script_p95_ms", "ms"),
        ("定时任务延迟 P95", "ops.schedule_p95_ms", "ms"),
        ("卡片提交延迟 P95", "ops.publish_p95_ms", "ms"),
    ])
    b.bars([
        ("API 响应时间", [("P50", "ops.http_p50_ms"), ("P95", "ops.http_p95_ms"), ("P99", "ops.http_p99_ms")], "ms",
         "计入 WebSocket 握手，排除连接存活时间及健康检查。分位数使用合并直方图估算。"),
        ("脚本执行时间", [("P50", "ops.script_p50_ms"), ("P95", "ops.script_p95_ms"), ("P99", "ops.script_p99_ms")], "ms",
         "包含等待执行槽、编译及外部请求等耗时。每次重试单独计数。"),
    ])
    b.plots([
        ("API 响应时间", [("P50", "ops.http_p50_ms"), ("P95", "ops.http_p95_ms"), ("P99", "ops.http_p99_ms")], "ms"),
        ("定时与发布延迟", [("首次执行 P95", "ops.schedule_p95_ms"), ("卡片提交 P95", "ops.publish_p95_ms")], "ms",
         "首次执行按定时触发的计划时刻计算，含错峰等待。卡片提交按有展示变更的任务计算，止于服务端事务提交。"),
    ])

    b.row("处理积压与卡片状态   ·   当前")
    b.stats([
        ("到期待运行", "queue.jobs_due"),
        ("最久等待", "queue.oldest_job_due_seconds", "s"),
        ("执行租约过期", "queue.expired_leases"),
        ("到期待推送", "queue.pushes_due"),
    ])
    b.stats([
        ("活跃卡片", "product.active_cards"),
        ("超过 1 天未更新", "product.unchanged_day_ratio", "percentunit"),
        ("超过 7 天未更新", "product.unchanged_week_ratio", "percentunit"),
    ])
    b.note("未更新占比按活跃卡片计算。静态卡片也可能长期不变。提交与更新时间来自服务端，无法推断桌面刷新和用户阅读时间。")

    b.row("故障影响   ·   昨日 UTC")
    b.stats([
        ("受影响账号", "product.affected"),
        ("任务失败账号", "product.job_failed_accounts"),
        ("投递失败账号", "product.delivery_failed_accounts"),
    ])
    b.plots([
        ("受影响账号", [("去重合计", "product.affected"), ("任务失败", "product.job_failed_accounts"),
                     ("投递失败", "product.delivery_failed_accounts")], "locale",
         "同一账号可同时遇到任务失败和投递失败，合计按账号去重。"),
        ("失败次数", [("任务", "jobs.failed"), ("推送", "apns_attempts.failed")]),
    ])

    b.row(f"Apple 日报   ·   会话 {b.date('sessions')}   ·   崩溃 {b.date('crashes')}   ·   千次会话比值 {b.date('stability')}")
    b.stats([
        ("会话", "business.sessions"),
        ("崩溃次数", "business.crashes"),
        ("每千次会话崩溃次数", "business.crashes_per_1k"),
    ])
    b.plots([
        ("每千次会话崩溃次数", [("崩溃次数 / 千次会话", "business.crashes_per_1k")], "locale",
         "仅覆盖 Apple 汇总报告可观测样本。缺失、未导入或缺少会话分母的日期留空。"),
    ])


def infrastructure(b):
    b.row("主机资源   ·   近 24 小时")
    b.stats([
        ("CPU 平均使用率", "ops.cpu", "percentunit"),
        ("内存使用峰值", "ops.memory_peak", "percentunit"),
        ("根分区使用峰值", "ops.disk_peak", "percentunit"),
        ("数据库大小", "ops.db_bytes", "bytes"),
    ])
    b.note("Linux 主机每分钟采样一次。内存与磁盘取样本峰值，数据库取最后一次观测。趋势图展示完整 UTC 日，未采集的日期留空。")
    b.plots([
        ("主机负载", [("CPU 平均", "ops.cpu"), ("内存峰值", "ops.memory_peak"), ("根分区峰值", "ops.disk_peak")], "percentunit"),
        ("数据库占用", [("PostgreSQL", "ops.db_bytes")], "bytes"),
    ])
    b.stats([
        ("主机入站", "ops.network_rx_bytes", "bytes"),
        ("主机出站", "ops.network_tx_bytes", "bytes"),
        ("脚本外部响应", "ops.fetch_response_bytes", "bytes"),
        ("沙盒 CPU 时间", "ops.sandbox_cpu_ms", "ms"),
    ])
    b.plots([
        ("主机网络流量", [("接收", "ops.network_rx_bytes"), ("发送", "ops.network_tx_bytes")], "bytes",
         "全机非回环接口合计。虚拟网络可能会重复计算流量。"),
        ("沙盒与脚本耗时", [("沙盒 CPU", "ops.sandbox_cpu_ms"), ("脚本总耗时", "ops.script_total_ms")], "ms",
         "沙盒 CPU 来自整个服务的 cgroup，包含预热。脚本总耗时包含等待外部请求的时间。"),
    ])

    b.row("自动化负载   ·   近 24 小时")
    b.stats([
        ("执行尝试", "ops.script_attempts"),
        ("定时任务首次执行", "ops.schedule_starts"),
        ("脚本总耗时", "ops.script_total_ms", "ms"),
        ("分钟采集覆盖率", "ops.coverage", "percentunit"),
    ])
    b.plots([
        ("脚本执行次数", [("执行尝试", "ops.script_attempts"), ("定时首次执行", "ops.schedule_starts")]),
        ("外部请求", [("请求次数", "ops.fetch_attempts"), ("失败次数", "ops.fetch_failed")]),
    ])

    b.row("账号资源分布   ·   昨日 UTC")
    b.stats([
        ("执行脚本的账号", "product.resource_accounts"),
        ("每账号脚本耗时", "product.avg_script_ms", "ms"),
        ("每账号响应数据", "product.avg_fetch_bytes", "bytes"),
        ("前 10% 账号耗时占比", "product.top_share", "percentunit"),
    ])
    b.plots([
        ("账号用量", [("执行尝试", "product.attempts"), ("外部请求", "product.fetches")], "locale",
         "工作区用量按 UTC 日归集。账号删除后，不再进入后续汇总。"),
        ("前 10% 账号耗时占比", [("脚本耗时占比", "product.top_share")], "percentunit",
         "按脚本执行总耗时降序排列，选取账号数向上取整。小样本下占比可能较高。"),
    ])

    b.row(f"服务成本（美元） {b.date('finance')}   ·   套餐用量 {b.date('plans')}")
    b.stats([
        ("每日直接成本", "business.cost", "currencyUSD"),
        ("每活跃账号成本", "business.unit_cost", "currencyUSD"),
        ("付费 CPU 占比", "business.paid_cpu_share", "percentunit"),
        ("付费流量占比", "business.paid_traffic_share", "percentunit"),
    ])
    b.plots([
        ("按套餐统计 CPU 时间", [("免费", "business.free_cpu_seconds"), ("付费", "business.paid_cpu_seconds")], "s"),
        ("按套餐统计外部流量", [("免费", "business.free_bytes"), ("付费", "business.paid_bytes")], "bytes"),
    ])
    b.note("仅统计已导入且能确认套餐归属的资源用量。套餐 CPU 时间不能由脚本耗时推算，缺少真实计量时留空。")

    b.row("异常与防护   ·   近 24 小时")
    b.bars([
        ("API 异常响应", [("4xx 合计", "ops.http_4xx"), ("未认证 401", "ops.http_401"),
                    ("无权限 403", "ops.http_403"), ("限流 429", "ops.http_429"), ("5xx 合计", "ops.http_5xx")]),
        ("执行异常与策略限制", [("脚本错误", "ops.script_errors"), ("执行超时", "ops.script_timeouts"),
                    ("沙盒错误", "ops.sandbox_errors"), ("资源限制", "ops.resource_limits"), ("外部请求拦截", "ops.fetch_blocked")]),
    ])
    b.stats([
        ("沙盒异常退出", "ops.sandbox_exits"),
        ("沙盒内存耗尽终止", "ops.sandbox_oom"),
        ("触发限流", "ops.http_429"),
        ("拦截外部请求", "ops.fetch_blocked"),
    ])
    b.plots([
        ("沙盒异常", [("超时", "ops.script_timeouts"), ("沙盒错误", "ops.sandbox_errors"), ("异常退出", "ops.sandbox_exits")], "locale",
         "异常退出仅计执行期间由监督进程确认并上报的非正常退出，计入沙盒错误合计。内存耗尽终止来自 cgroup。"),
        ("策略限制", [("资源限制", "ops.resource_limits"), ("限流", "ops.http_429"), ("外部请求拦截", "ops.fetch_blocked")], "locale",
         "权限和目标地址检查可能在网络请求发出之前就已拦截。资源限制与付费名额分开计量。"),
    ])
    b.row("授权与账号删除   ·   昨日 UTC")
    b.stats([
        ("签发 Agent 授权", "product.agent_issued"),
        ("撤销 Agent 授权", "product.agent_revoked"),
        ("删除账号", "product.deleted_accounts"),
    ])
    b.plots([
        ("授权变更", [("签发", "product.agent_issued"), ("撤销", "product.agent_revoked")]),
        ("删除账号", [("账号", "product.deleted_accounts")]),
    ])
