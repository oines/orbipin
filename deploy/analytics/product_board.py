"""Product pages. Titles distinguish account activity, automatic outputs and device sync."""

from collect import BINS

RATE = "percentunit"


def overview(b):
    a = b.current["activation.observed_for_24h"]
    n = b.current["activation.first_card_within_24h"]
    b.row("使用概览   ·   截至快照")
    b.stats(
        [
            ("累计登录账号", "accounts.signed_in"),
            (
                f"首日激活   ·   {n} / {a}" if a else "首日激活",
                [("激活率", "activation.ratio")],
                RATE,
                "已登录满 24 小时的账号中，首次登录 24 小时内发布过卡片的占比。包含内置示例。",
            ),
            ("当前有活跃卡片的账号", "accounts.active_card"),
            ("每周有自动产出的账号", "product.auto_week"),
        ]
    )
    b.stats(
        [
            ("首次登录 · 24h", "window.new_accounts"),
            ("首次发布卡片 · 24h", "window.first_card_accounts"),
            ("任务成功率 · 24h", [("成功率", "jobs.ratio")], RATE),
            ("APNs 接受率 · 24h", [("接受率", "apns_attempts.ratio")], RATE),
        ]
    )
    b.bars(
        [
            (
                "接入进度   ·   累计账号",
                [
                    ("Apple 登录", "accounts.signed_in"),
                    ("签发接入指令", "accounts.issued_agent"),
                    ("已用接入指令", "accounts.authenticated_agent"),
                    ("接入且有卡片", "accounts.authenticated_agent_and_card"),
                ],
                "locale",
                "私密链接可能被预取。最后一项指两项都发生过，未限定先后顺序。",
            ),
            (
                "功能使用   ·   近 24 小时账号",
                [
                    ("设备发起请求", "accounts.device_request_24h"),
                    ("任务执行成功", "window.successful_job_accounts"),
                    ("按钮任务完成", "window.successful_action_accounts"),
                    ("登记实时活动", "window.live_activity_registered_accounts"),
                ],
                "locale",
                "设备请求包含后台同步，任务包含自动运行。",
            ),
        ]
    )
    b.stats(
        [
            ("任务结果 · 24h", [("完成", "jobs.done"), ("失败", "jobs.failed"), ("跳过", "jobs.skipped")]),
            (
                "推送请求 · 24h",
                [
                    ("接受", "apns_attempts.accepted"),
                    ("失败", "apns_attempts.failed"),
                    ("跳过", "apns_attempts.skipped"),
                ],
            ),
            (
                "队列现状",
                [
                    ("待运行", "queue.jobs_due"),
                    ("执行超时", "queue.expired_leases"),
                    ("待推送", "queue.pushes_due"),
                ],
            ),
            ("最久等待时间", "queue.oldest_job_due_seconds", "s"),
        ]
    )
    b.row(f"过去 30 个完整 UTC 日   ·   已收集 {b.data.collected} 天")
    b.plots(
        [
            (
                "首次登录与发布   ·   账号",
                [("首次登录", "window.new_accounts"), ("首次发布卡片", "window.first_card_accounts")],
            ),
            (
                "功能使用   ·   账号",
                [
                    ("任务完成", "window.successful_job_accounts"),
                    ("按钮任务完成", "window.successful_action_accounts"),
                    ("登记实时活动", "window.live_activity_registered_accounts"),
                ],
            ),
        ]
    )
    b.plots(
        [
            (
                "成功率与推送接受率",
                [("任务成功率", "jobs.ratio"), ("APNs 接受率", "apns_attempts.ratio")],
                RATE,
            ),
            ("失败次数", [("任务失败", "jobs.failed"), ("推送请求失败", "apns_attempts.failed")]),
        ]
    )
    b.row("订阅与收入   ·   以各组最后导入日为准")
    b.stats(
        [
            ("付费订阅 · " + b.date("state"), "business.active_paid"),
            ("月经常性收入 · " + b.date("finance"), "business.mrr", "currencyUSD"),
            ("预估所得 · " + b.date("purchases"), "business.proceeds", "currencyUSD"),
        ]
    )


def growth(b):
    b.row("账号增长   ·   完整 UTC 日")
    b.stats(
        [
            ("昨日新增", "product.new_day"),
            ("近 7 日新增", "product.new_week"),
            ("前 7 日新增", "product.new_prev_week"),
            ("新增账号周环比", "product.growth", RATE),
        ]
    )
    b.plots(
        [
            ("新增与注销", [("首次登录", "window.new_accounts"), ("账号删除", "product.deleted_accounts")]),
            ("登录账号存量", [("仍保留的账号", "accounts.signed_in")]),
        ]
    )
    b.row("可观测的主动使用   ·   完整 UTC 日内按账号去重")
    b.stats(
        [
            ("日活 DAU", "product.dau"),
            ("周活 WAU", "product.wau"),
            ("月活 MAU", "product.mau"),
            ("连续两周有自动产出", "product.auto_both"),
        ]
    )
    b.note(
        "主动操作包括提交卡片操作、在 App 内管理程序和增减 Agent 授权。单纯查看、后台同步、自动执行不计入。日、周、月分别取最近 1、7、30 个完整 UTC 日。"
    )
    b.stats(
        [
            ("前一周主动使用", "product.prev_wau"),
            ("本周沉默", "product.lost"),
            ("周沉默率", "product.attrition", RATE),
            (
                "间隔一周后回流",
                "product.returning",
                "locale",
                "近 30 天曾使用，上周没有主动操作，本周再次主动操作。",
            ),
        ]
    )
    b.plots(
        [
            ("主动操作账号", [("DAU", "product.dau"), ("WAU", "product.wau"), ("MAU", "product.mau")]),
            (
                "自动化与主动使用   ·   每周账号",
                [
                    ("自动产出", "product.auto_week"),
                    ("主动使用", "product.wau"),
                    ("两者兼有", "product.active_and_auto"),
                ],
            ),
        ]
    )
    b.row("新账号留存   ·   每项汇总最近 30 批已到观察日的账号")
    for label, key in [("主动操作", "retained"), ("自动产出", "served")]:
        b.stats(
            [
                (
                    f"D{n} {label} · 样本 {b.current.get('product.d%d_eligible' % n) or '—'}",
                    f"product.d{n}_{key}_ratio",
                    RATE,
                )
                for n in (1, 7, 14, 30)
            ]
        )
    b.note(
        "以首次登录为第 0 日。按第 N 日是否有操作或自动产出分别计数。趋势横轴为观察日，D7 对应 7 天前首次登录的账号，无合格账号的日期留空。"
    )
    for key, title in (("active", "主动操作留存"), ("auto", "自动产出留存")):
        b.plots([(title, [(f"D{n}", f"product.d{n}_{key}_ratio") for n in (1, 7, 14, 30)], RATE)])
    b.row("已登录的设备   ·   当前未撤销")
    b.stats(
        [
            ("设备记录", "product.devices"),
            ("多设备账号", "product.multi_device"),
            ("多设备占比", "product.multi_rate", RATE),
            ("7 日内多设备有请求", "product.multi_recent"),
        ]
    )
    os_keys = sorted((k for k in b.current if k.startswith("product.os_")), key=lambda k: (-b.current[k], k))[
        :8
    ]
    os_series = [(k[11:].replace("_", " "), k) for k in os_keys]
    b.bars(
        [
            (
                "设备类型",
                [
                    ("iPhone", "product.family_iphone"),
                    ("iPad", "product.family_ipad"),
                    ("Mac", "product.family_mac"),
                    ("其他", "product.family_other"),
                ],
            ),
            ("登录时系统主版本   ·   最多 8 项", os_series or [("暂无版本数据", "unknown")]),
        ]
    )
    from business_board import acquisition

    acquisition(b)


def adoption(b):
    b.row("新账号首次体验   ·   自采集启用后登录的新账号")
    b.stats(
        [
            ("统计期新账号", "product.tracked"),
            ("观察满 24 小时", "product.mature"),
            ("首日获得程序输出", "product.first_day_output", RATE),
            ("Agent 创建后 24h 产出", "product.agent_output_rate", RATE),
        ]
    )
    b.bars(
        [
            (
                "Agent 创建路径   ·   覆盖账号",
                [
                    ("签发授权", "product.first_agent_issued"),
                    ("使用授权", "product.first_agent_used"),
                    ("创建程序", "product.first_create_agent"),
                    ("成功运行", "product.first_agent_run"),
                    ("有输出", "product.first_agent_output"),
                ],
            ),
            (
                "从登录到首次完成的中位时间",
                [
                    ("签发授权", "product.p50_agent_issued"),
                    ("使用授权", "product.p50_agent_used"),
                    ("Agent 创建", "product.p50_create_agent"),
                    ("首次成功运行", "product.p50_first_run"),
                    ("首次产生输出", "product.p50_output"),
                ],
                "s",
            ),
        ]
    )
    b.stats(
        [
            ("首日安装示例", "product.first_day_example", RATE),
            ("首日 Agent 创建", "product.first_day_agent", RATE),
            ("示例曾产出 · 账号", "product.first_example_output"),
            ("Agent 曾产出 · 账号", "product.first_agent_output"),
        ]
    )
    b.note(
        "示例与 Agent 路径可重叠。使用授权可能来自链接预取。输出指程序成功提交活跃卡片或向已登记设备排入通知，无法证明用户看到了它。"
    )
    b.row("程序与卡片   ·   当前工作区")
    b.stats(
        [
            ("程序总数", "product.programs"),
            ("每账号程序", "product.avg_programs"),
            ("启用率", "product.enabled_rate", RATE),
            ("停用率", "product.disabled_rate", RATE),
        ]
    )
    b.stats(
        [
            ("卡片总数", "product.cards"),
            ("活跃卡片", "product.active_cards"),
            ("每账号活跃卡片", "product.avg_cards"),
            ("活跃卡片平均天数", "product.avg_age"),
        ]
    )
    b.stats(
        [
            ("有效 Agent 授权", "product.agents"),
            ("每账号授权", "product.avg_agents"),
            ("用过的有效授权", "product.used_agents"),
            ("有有效授权的账号", "product.has_agent"),
        ]
    )

    def bins(name):
        return [
            (label, f"product.{name}_{n}")
            for label, n in zip(("0", "1", "2", "3", "4–5", "6–10", "11+"), BINS)
        ]

    b.bars([("程序数分布 · 账号", bins("programs")), ("活跃卡片数分布 · 账号", bins("active_cards"))])
    b.bars(
        [
            ("已启用小组件的卡片数 · 账号", bins("widget_cards")),
            (
                "已启用触发器",
                [
                    ("固定间隔", "product.interval_triggers"),
                    ("定时规则", "product.cron_triggers"),
                    ("Webhook", "product.hook_triggers"),
                    ("按钮", "product.action_triggers"),
                ],
            ),
        ]
    )
    b.note(
        "小组件名额按工作区内启用该展示位置的独立卡片计算，同一卡片的多个尺寸只算一次。无法得知实际桌面摆放数量。"
    )
    b.row("操作与结果   ·   昨日 UTC")
    b.stats(
        [
            ("收到卡片操作", "product.action"),
            ("操作账号", "product.action_accounts"),
            ("按钮任务完成", "product.job_action"),
            ("按钮任务成功率", "product.action_rate", RATE),
        ]
    )
    b.stats(
        [
            ("登记实时活动", "product.live_start"),
            ("结束的平均时长", "product.avg_live_ms", "ms"),
            ("APNs 接受普通通知", "product.notification_sent"),
            ("名额限制拦截账号", "product.limit_hit_accounts"),
        ]
    )
    b.stats(
        [
            ("程序删除", "product.program_deleted"),
            ("删除时平均存续时长", "product.avg_life_ms", "ms"),
            ("卡片删除", "product.card_deleted"),
            ("Agent 创建成功率", "product.agent_created_ratio", RATE),
        ]
    )
    b.plots(
        [
            (
                "程序生命周期",
                [
                    ("Agent 创建", "product.create_agent"),
                    ("安装示例", "product.create_example"),
                    ("停用", "product.disabled"),
                    ("删除", "product.program_deleted"),
                ],
            ),
            ("创建失败", [("Agent", "product.agent_create_failed"), ("示例", "product.example_failed")]),
        ]
    )
    b.plots(
        [
            (
                "任务完成次数",
                [
                    ("定时", "product.job_timer"),
                    ("Webhook", "product.job_webhook"),
                    ("按钮", "product.job_action"),
                    ("手动或示例", "product.job_manual"),
                ],
            ),
            (
                "操作与输出账号",
                [
                    ("卡片操作", "product.action_accounts"),
                    ("程序有输出", "product.output_accounts"),
                    ("自动产出", "product.automated_accounts"),
                ],
            ),
        ]
    )
