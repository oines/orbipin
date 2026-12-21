# 补充商店、订阅与成本日报

[Grafana](../deploy/analytics/README.md) 默认只使用已有记录。没有 Apple 报表、未开通内购、缺少结算数据、没有观测样本时，对应指标留空。导入工具只处理已取得的报表，不能开通付费、确认购买或授予权益。以下说明适用于最近 30 个完整 UTC 日。

## 导入一个统计日

在项目根目录运行 [business.py](../deploy/stats/business.py)，只需 Python 3.9 或更新版本。原始文件保存在可信电脑的私有目录。下面的 `APP_ID` 取自 App Store Connect 中 OrbiPin 的数字 Apple ID。首次导入会在空目录中创建私有的 `.app-id` 文件绑定这个编号，防止意外合并其他应用的数据。目录中有无关文件或后续导入编号不匹配时将拒绝写入。

1. 按 Apple [Analytics Reports 说明](https://developer.apple.com/help/app-store-connect-analytics/overview/analytics-reports-api/) 取得所需的日报。首次请求需要相应管理权限。使用 [下载接口](https://developer.apple.com/documentation/appstoreconnectapi/downloading-analytics-reports) 选择 `DAILY`、标准版和同一实例的全部分片，按下载元数据检查大小和校验值。用已有的安全渠道保存下载文件，不要把 API 密钥、签名下载链接或原始文件放入仓库。
2. 提供含目标日期的 UTF-8 制表符文件，可直接读取 `.gz`。按需选择一个或多个参数。下面假设每类报告各有一个分片，下载报告有两个分片。
3. 先将结果保存到新的本地私有目录检查。确认日期、范围和数值后，用同样的输入把 `--output` 换成 `--ssh-host` 写入生产统计目录。重新启动本机看板可见新快照。

```sh
day=$(date -u -v-5d +%F)  # macOS 示例，改为报表中实际的统计日期
reports="$HOME/Private/OrbiPin"
python3 -B deploy/stats/business.py --date "$day" --app-id "$APP_ID" \
  --downloads "$reports"/downloads-1.tsv.gz "$reports"/downloads-2.tsv.gz \
  --discovery "$reports"/discovery.tsv.gz --installs "$reports"/installs.tsv.gz \
  --sessions "$reports"/sessions.tsv.gz --crashes "$reports"/crashes.tsv.gz \
  --output "$reports"/checked
cat "$reports/checked/$day.json"
```

订阅报表和自有财务数据可以分开到达。下面的命令会通过已核实的 SSH 连接写入服务器，需具有写权限。只读的看板连接无法导入。若某种来源尚不存在，省略对应参数。

```sh
python3 -B deploy/stats/business.py --date "$day" --app-id "$APP_ID" \
  --state "$reports"/state.tsv.gz --events "$reports"/events.tsv.gz \
  --purchases "$reports"/purchases.tsv.gz --internal "$reports"/internal.json \
  --ssh-host "$ORBIPIN_SSH_HOST"
```

读取 Apple 报表时按 `App Apple Identifier` 和 `Date` 筛选，订阅事件用 `Event Date`。包含其他应用、缺少所选日期、同一文件重复指定、缺少必填列或数据无效的导入会中止。日粒度、完整分片和同一来源版本需在下载时核对。导入器校验结构和取值，不会对报表来源做联网认证。不要将周报、月报、历史版 Sales and Trends 报告、标准版和详细版混在一起。遇到[延迟或修订](https://developer.apple.com/documentation/analytics-reports/data-completeness-corrections)，重新提交**该日期该来源完整的最新分片**，避免把两个版本相加或只导入增量。

## 看板指标与报表口径

| 参数与 Apple 数据源 | 本地汇总方式 |
| --- | --- |
| `--discovery` [App Store Discovery and Engagement](https://developer.apple.com/documentation/analytics-reports/app-store-discovery-and-engagement) | 将列表曝光和页面浏览的 `Counts` 分别求和。未把点击或页面浏览计入列表曝光。 |
| `--downloads` [App Store Downloads](https://developer.apple.com/documentation/analytics-reports/app-download) | 分别统计首次下载与重新下载。首次下载按来源和店面分布，地区只反映商店。排除更新和备份恢复。每日新增登录账号与当天首次下载之比仅供对照，两者可能不是同一批人。 |
| `--installs` [App Store Installations and Deletions](https://developer.apple.com/documentation/analytics-reports/app-installs) | 分别汇总安装和删除次数，可能包含重新安装。仅有安装数据不能证明首次打开。 |
| `--sessions` [App Sessions](https://developer.apple.com/documentation/analytics-reports/app-sessions) 与 `--crashes` [App Crashes](https://developer.apple.com/documentation/analytics-reports/app-crashes) | 同一天都有数据且会话数大于零时，计算崩溃次数 × 1,000 ÷ 会话数。两项均受 Apple 数据共享选择和小样本限制影响。不能推断崩溃用户比例。 |
| `--state` [App Store Subscription State](https://developer.apple.com/documentation/analytics-reports/subscription-state) | 付费份数为全价、保留价、附条件价格及有效付费优惠之和。按标准周期统计月订阅、年订阅和各自占比，其他周期仍在分母中。单列付费中关闭自动续订的份数、试用与账单异常。 |
| `--events` [App Store Subscription Event](https://developer.apple.com/documentation/analytics-reports/subscription-event) | 付费开始含直接开始或重启、付费优惠开始及免费试用转付费。续期含一般续期与付费优惠续期。主动和非主动流失排除免费试用。订阅事件次数与去重账号数分别展示。 |
| `--purchases` [App Store Purchases](https://developer.apple.com/documentation/analytics-reports/app-store-purchase) | 按行加总美元销售额和扣除佣金及适用税费后的 Apple 预估所得，保留负值。全额退款笔数取负购买数的绝对值。部分退款会减少金额，但不能从合计为零的购买数推断具体笔数。 |

Apple 数据按 [App Analytics 的 UTC 日期和估算汇率口径](https://developer.apple.com/help/app-store-connect/measure-app-performance/differences-in-reporting-tools) 展示。财务核算另用已结算金额，不直接从预估所得推算毛利。导入器只处理可加总的计数和金额，不跨分片相加去重人数。

## 自有聚合数据

`--internal` 接收一个统计日的财务、运营或计费系统汇总。以下数字仅演示字段和计算方式，不能作为真实报表导入。顶层 `app_id` 是字符串，时间与命令行日期一致，金额统一美元。只提供有证据的字段，未知值直接省略。禁止包含账号、交易号、设备、原始事件或自由文本。

```json
{
  "day": "2026-12-16",
  "app_id": "1234567890",
  "currency": "USD",
  "metrics": {
    "monthly_recurring": 100, "annual_recurring": 600,
    "settled": 22.6, "cost": 8, "active_users": 200,
    "ended_accounts": 3, "ended_proceeds": 84,
    "paid_accounts": 40, "new_payers": 4,
    "cancellations": 1, "expirations": 1,
    "renewal_due": 10, "renewed": 9,
    "starting_paid": 37, "lost_paid": 1,
    "free_eligible": 20, "converted": 3,
    "limit_reached": 5, "limit_converted": 2,
    "free_d7_base": 18, "free_d7_active": 6,
    "paid_d7_base": 4, "paid_d7_active": 3,
    "free_d30_base": 12, "free_d30_active": 2,
    "paid_d30_base": 3, "paid_d30_active": 2,
    "free_cpu_seconds": 230.1, "paid_cpu_seconds": 82.5,
    "free_bytes": 9600, "paid_bytes": 10500
  }
}
```

### 财务组

- `monthly_recurring` 和 `annual_recurring` 是日末同一口径有效合同的月度金额与年度金额，按实际套餐和折扣汇总。两者成对提供。MRR 为月度金额加年度金额除以 12，ARR 为 12 倍 MRR。示例得到 150 美元与 1,800 美元。不能用当天收款代替合同金额。
- `settled` 是结算后归属于当日的实收分摊额，`cost` 为当日直接服务成本。毛利为两者之差，实收为正时计算毛利率。提供同日去重活跃账号数 `active_users` 及成本后可计算单位服务成本。
- `ended_accounts` 与 `ended_proceeds` 是统计范围内已结束付费生命周期的去重账号数及其累计实际所得。LTV 取后者除以前者，只反映该批已结束的账号，不能外推尚在续费的用户。选择固定观察规则，保持跨日可比。

### 账号与转化组

- 按工作区在来源系统内去重。日末有效付费、当日首次付费、关闭续订、权益到期分别记录，关闭续订不立即终止权益。
- `renewed / renewal_due` 基于同批到期待续的账号，`lost_paid / starting_paid` 基于日初付费账号当日失去权益的情况。不要直接用 Apple 当日所有续期和流失事件拼凑分母。
- `converted / free_eligible` 和 `limit_converted / limit_reached` 分别观察首次免费注册、首次触达免费上限后的 7 天付费转化。按满 7 天的日期提供汇总，每对分子仅统计同一组分母里在观察期内首次付费的账号。例如统计日 12 月 16 日对应 12 月 9 日首次触达的账号。两组可能重叠。

### 套餐组

- `free_d7`、`paid_d7`、`free_d30`、`paid_d30` 各自提供 `_base` 与 `_active`。以首次登录时的权益分组，按回访日统计，分母为 7 或 30 个 UTC 日前首次登录的账号数，分子为其中当日有主动行为的账号数。后台运行不能计入主动留存。
- CPU 秒数和外部流量字节按消费时的套餐汇总，每类资源免费、付费数值成对提供。付费占比以已知套餐的总消耗为分母。未接入实时权益数据时不填。

## 保存、重试与隐私

只有明确选择 `--ssh-host` 才通过 SSH 把白名单内的数值汇总提交给[归档脚本](../deploy/stats/save_business.py)。默认服务器路径为 `/var/lib/orbipin-stats/business/YYYY-MM-DD.json`。不要向不可信的远程主机执行导入。日报目录权限为 0700，文件为 0600，不在仓库或公共目录保存报表。原始文件由操作者按需另行清理。

同日每种 Apple 报告及三个自有组各自整体替换。重新导入某组时带上该组该日所有已知字段，其他组不受影响。保存时加锁、原子替换，并清理超出最近 30 个完整 UTC 日的旧业务文件。分母为零时比率留空。当前数值对应各来源最近的有效日期，趋势按实际日期排列，不能把不同日期的当前值拼在一起重新计算比率。
