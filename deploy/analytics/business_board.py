"""Panels for imported, complete UTC days. Each source can arrive at a different time."""

USD = "currencyUSD"
RATE = "percentunit"


def acquisition(b):
    b.row(f"App Store 首次下载及来源  ·  {b.date('downloads')}")
    b.stats([
        ("首次下载", "business.downloads"),
        ("重新下载", "business.redownloads"),
        ("新增账号 / 首次下载", "business.signups_per_download", RATE),
    ])
    b.bars([
        ("首次下载来源", [
            ("商店搜索", "business.source_search"), ("商店浏览", "business.source_browse"),
            ("其他 App", "business.source_app"), ("网页", "business.source_web"),
            ("其他或未知", "business.source_other"),
        ]),
        ("首次下载店面", [
            ("美国", "business.region_us"), ("中国大陆", "business.region_cn"),
            ("中国香港", "business.region_hk"), ("中国台湾", "business.region_tw"),
            ("日本", "business.region_jp"), ("其他或未知", "business.region_other"),
        ], "locale", "店面取自 Apple 的下载报告，不能推断用户的实际位置。"),
    ])
    b.plots([
        ("商店下载", [("首次下载", "business.downloads"), ("重新下载", "business.redownloads")]),
        ("新增账号 / 首次下载", [("当日汇总比", "business.signups_per_download")], RATE,
         "同一天两组人数可能来自不同批次。即使超过 100% 也不代表统计错误。"),
    ])
    b.note("新增账号和首次下载按同一天汇总，无法逐人关联。跨日注册、不同渠道和多账号都可能影响比值。")
    b.row(f"商店曝光 {b.date('discovery')}  ·  安装与删除 {b.date('installs')}")
    b.stats([
        ("商店列表曝光", "business.impressions"), ("商店页面浏览", "business.page_views"),
    ])
    b.plots([
        ("商店触达次数", [("列表曝光", "business.impressions"), ("页面浏览", "business.page_views")]),
        ("安装与删除次数", [("安装", "business.installs"), ("删除", "business.deletions")], "locale",
         "来自同意向 Apple 和开发者共享数据的设备。安装可以包含重新安装。"),
    ])
    b.note("Apple 报表可能延迟或省略小样本。用户安装后是否打开 App 无法由下载量推断。")


def revenue(b):
    b.row(f"经常性收入  ·  美元  ·  {b.date('finance')}")
    b.stats([
        ("月经常性收入 MRR", "business.mrr", USD), ("年经常性收入 ARR", "business.arr", USD),
        ("已结束付费账号平均实收 LTV", "business.ltv", USD),
    ])
    b.note("按日末有效合同金额月化和年化。已结束付费账号的平均累计实收仅反映已观察的生命周期。空白表示缺少来源或分母。")
    b.stats([
        ("已结束付费的账号", "business.ended_accounts"),
        ("这些账号的累计实收", "business.ended_proceeds", USD),
    ])
    b.row(f"订阅构成  ·  Apple  ·  {b.date('state')}")
    b.stats([
        ("有效付费订阅", "business.active_paid"), ("已关闭自动续期", "business.auto_renew_off"),
        ("免费试用", "business.trials"), ("账单异常", "business.billing_issues"),
    ])
    b.bars([
        ("付费订阅份数", [("月订阅", "business.monthly"), ("年订阅", "business.annual")]),
        ("占全部有效付费订阅", [("月订阅", "business.monthly_share"), ("年订阅", "business.annual_share")],
         RATE, "按标准订阅期限统计，其他周期也在分母中。"),
    ])
    b.plots([
        ("付费订阅份数", [("有效付费", "business.active_paid"), ("关闭自动续期", "business.auto_renew_off")]),
        ("月经常性收入", [("MRR", "business.mrr")], USD),
    ])
    b.row(f"付费订阅事件  ·  Apple  ·  {b.date('events')}")
    b.stats([
        ("付费开始或恢复", "business.new_paid"), ("付费续期", "business.renewals"),
        ("主动流失", "business.voluntary_churn"), ("非主动流失", "business.involuntary_churn"),
    ])
    b.plots([
        ("开始与续期次数", [("开始或恢复", "business.new_paid"), ("续期", "business.renewals")]),
        ("流失事件", [("主动", "business.voluntary_churn"), ("非主动", "business.involuntary_churn")]),
    ])
    b.row(f"账号付费与续订  ·  {b.date('funnel')}")
    b.stats([
        ("付费账号", "business.paid_accounts"), ("首次付费账号", "business.new_payers"),
        ("取消续订账号", "business.cancellations"), ("权益到期账号", "business.expirations"),
    ])
    b.stats([
        ("免费转付费率", "business.paid_rate", RATE), ("触及额度后付费率", "business.limit_conversion", RATE),
        ("续订率", "business.renewal_rate", RATE), ("付费流失率", "business.churn_rate", RATE),
    ])
    b.bars([
        ("免费账号的 7 天付费转化", [
            ("新增免费", "business.free_eligible"), ("新增后转付费", "business.converted"),
            ("首次触及额度", "business.limit_reached"), ("触及额度后转付费", "business.limit_converted"),
        ], "locale", "两个独立群体分别从注册、首次达到免费额度起算 7 天，按完成观察的日期展示。"),
        ("续订与流失的账号基数", [
            ("到期应续", "business.renewal_due"), ("成功续订", "business.renewed"),
            ("日初付费", "business.starting_paid"), ("其中流失", "business.lost_paid"),
        ]),
    ])
    b.plots([
        ("7 天内转付费", [("新增免费", "business.paid_rate"), ("触及额度", "business.limit_conversion")], RATE),
        ("续订与付费流失", [("续订率", "business.renewal_rate"), ("流失率", "business.churn_rate")], RATE),
    ])
    b.note("Apple 按订阅或事件计数。内部数据按工作区去重。触及免费额度与新增免费账号分别观察 7 天。取消续订后，权益可继续有效至到期。")
    b.row(f"按首次登录时的套餐查看主动留存  ·  {b.date('plans')}")
    b.plots([
        ("第 7 日主动留存", [("免费", "business.free_d7"), ("付费", "business.paid_d7")], RATE),
        ("第 30 日主动留存", [("免费", "business.free_d30"), ("付费", "business.paid_d30")], RATE,
         "按回访日展示，比较 30 天前首次登录的账号中当天有主动行为的比例。"),
    ])
    b.bars([
        ("第 7 日留存样本", [
            ("免费基数", "business.free_d7_base"), ("免费回访", "business.free_d7_active"),
            ("付费基数", "business.paid_d7_base"), ("付费回访", "business.paid_d7_active"),
        ]),
        ("第 30 日留存样本", [
            ("免费基数", "business.free_d30_base"), ("免费回访", "business.free_d30_active"),
            ("付费基数", "business.paid_d30_base"), ("付费回访", "business.paid_d30_active"),
        ]),
    ])
    b.row(f"Apple 预估销售与所得  ·  {b.date('purchases')}")
    b.stats([
        ("销售额（扣退款）", "business.gross", USD), ("预估所得", "business.proceeds", USD),
        ("全额退款笔数", "business.refunds"),
    ])
    b.row(f"收入与服务成本  ·  美元  ·  {b.date('finance')}")
    b.stats([
        ("归属当日的实收", "business.settled", USD), ("直接成本", "business.cost", USD),
        ("毛利", "business.profit", USD), ("毛利率", "business.margin", RATE),
    ])
    b.plots([
        ("销售额及预估所得", [("销售额", "business.gross"), ("预估所得", "business.proceeds")], USD),
        ("每个活跃账号的日服务成本", [("单位成本", "business.unit_cost")], USD),
    ])
    b.stats([
        ("参与计费分摊的活跃账号", "business.active_users"),
        ("每个活跃账号的成本", "business.unit_cost", USD),
    ])
    b.note("Apple 预估所得已扣除佣金和适用税费。毛利按同一服务日的实际结算分摊额减去直接服务成本，只有预估值时留空。")
