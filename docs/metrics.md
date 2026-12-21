# OrbiPin 运营统计

[本机 Grafana](../deploy/analytics/README.md) 展示产品概览、增长与留存、激活与使用、订阅与收入、服务质量、资源与安全。数据来自业务请求、程序执行结果、主机采样和可选的 Apple 与经营日报。没有增加客户端埋点。

## 获取报告

[orbipin-stats](../server/cmd/orbipin-stats/main.go) 在数据库主机上输出一份 JSON。它通过本地 PostgreSQL 对等认证连接，运行时不需要 Apple 或用户密钥。命令没有公网接口，不会向第三方发送数据。

在仓库根目录构建 Linux x86-64 版本。当前发布包自动提供 `/opt/orbipin/current/orbipin-stats`，以下独立构建用于首次安装定时器及旧版本回退。

```sh
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags='-s -w' \
  -o bin/orbipin-stats ./server/cmd/orbipin-stats
```

将仓库中的 `deploy/stats/` 一并复制到服务器。按需手动查询时以 `orbipin` 身份运行 CLI。系统会通过本地 Unix socket 与 PostgreSQL 对等认证，不需要另存数据库密码。

```sh
runuser -u orbipin -- /opt/orbipin/current/orbipin-stats
runuser -u orbipin -- /opt/orbipin/current/orbipin-stats -yesterday
```

默认的 `window` 是过去 24 小时。`-yesterday` 把它切换到上一个完整的 UTC 自然日，包含开始时刻，不含结束时刻。`ops` 同样按该窗口统计。`product` 的存量和首次行为按查询时刻 `as_of_utc` 统计，活跃与留存按截至昨天的完整 UTC 日统计。成功率及留存率取值范围为 0 到 1，增长率和跨来源汇总比值可能超出此区间。分母为零时显示 `null`。

## 每日汇总

将二进制和安装目录放在主机上，由管理员执行以下命令。脚本会安装 CLI、启用定时器并立即生成一份前一天的报告。再次安装时会更新 CLI 和脚本。以后的发布会同时切换统计命令。定时器和以 root 身份运行的归档脚本改动仍由管理员维护。

```sh
sh deploy/stats/install.sh ./bin/orbipin-stats
systemctl list-timers orbipin-stats.timer
systemctl show orbipin-stats.service -p Result -p ExecMainStatus
ls -l /var/lib/orbipin-stats
```

每天 00:10 UTC，`orbipin-stats.service` 以普通服务账号查询昨日指标，将结果原子写入 `/var/lib/orbipin-stats/YYYY-MM-DD.json`。目录权限为 0700，文件权限为 0600，所有者均为 root。统计过程只走本地 PostgreSQL，禁止外部联网，未配置任何外部上报。不要把报告加入 Git、公共构建产物或公开路由。

用 `systemctl start orbipin-stats.service` 重试失败的汇总，同一 UTC 日的成功重跑会替换对应文件。失败时保留已有的完整报告。主机关机错过周期后，定时器恢复时只生成上一个完整 UTC 日的报告。排查失败时使用 `journalctl -u orbipin-stats.service`，停用使用 `systemctl disable --now orbipin-stats.timer`。

## 首张卡片

`accounts` 按仍存在的工作区去重。同一个人在 iPhone 和 Mac 登录、创建多个 Agent 或为一张卡片发布多个布局，各阶段仍只记一个账号。

| 字段 | 含义 |
| --- | --- |
| `signed_in` | 至少注册过一台设备的账号。退出登录仍保留历史。 |
| `issued_agent` | 这些账号中曾经签发 Agent 凭据的账号。 |
| `authenticated_agent` | 出现过 Agent 凭据使用记录的账号。私有 Skill 链接被读取也算一次，可能来自预取。 |
| `authenticated_agent_and_card` | 同时满足上一项且发布过至少一张卡片。无法从这些记录确定发布人和步骤先后。 |
| `active_card` | 当前有至少一条未过期、未暂停、未移除的活跃展示记录。 |
| `device_request_24h` | 过去 24 小时有设备或管理凭据请求。包括后台同步，不能用作日活人数。 |

`activation.ratio` 计算首次登录后 24 小时内发布过卡片的比例。分母只包含首次设备注册已满 24 小时的账号，分子按首次成功写入展示记录的时间计算，包含静态卡片。可在 `observed_for_24h` 和 `first_card_within_24h` 查看样本量。两项都是截至当前的累计人数。

若签发很多、鉴权很少，先排查复制接入指令和读取私有链接的体验。若鉴权后很少创建卡片，再检查 Agent 的发布、布局校验和脚本运行错误。服务端尚无桌面渲染或浏览回执，不能据此推断曝光或实际同步率。七日主动留存另按业务操作统计。

## 使用和可靠性

| 字段 | 含义 |
| --- | --- |
| `window.new_accounts` 和 `first_card_accounts` | 窗口内首次登录和首次发布卡片的人数。两组账号可能不同，两者相除不能代替激活率。 |
| `window.successful_job_accounts` | 至少成功执行一个任务的账号，包括自动运行。 |
| `window.successful_action_accounts` | 至少有一个按钮触发的任务成功完成的账号。未关联程序的按钮不在此列。 |
| `window.live_activity_registered_accounts` | 设备在窗口内首次登记了某次实时活动的账号。 |
| `window.jobs` | 按最终状态更新时间计数。成功率为完成数除以完成和失败总数。跳过单列，重试成功仍只算一次。 |
| `window.apns_attempts` | APNs 接受次数除以接受和失败总次数。每次重试单独计数。未发出的请求计入跳过，例如未配置密钥。 |
| `queue` | 当前到期等待执行数、最久等待秒数、租约过期数和到期待推送数。持续升高时排查调度及执行器。 |

Apple 接受请求后仍可能延迟或丢弃通知。实际推送状态可在 [Push Notifications Console](https://developer.apple.com/notifications/push-notifications-console/) 查看汇总趋势。安装、会话、崩溃和反馈使用 [TestFlight](https://developer.apple.com/help/app-store-connect/test-a-beta-version/testflight-overview/)。正式发布后可补看 [App Store Connect Analytics](https://developer.apple.com/app-store-connect/analytics/)，使用数据受共享意愿和隐私阈值限制。

## 产品统计

[数据库迁移](../server/internal/store/migrations/00003_product_metrics.sql) 为工作区保存每天每类操作的次数和首次里程碑时间，按 UTC 归日。首次登录取第一台设备的注册时间。首次发布取最早的现存展示记录和保留的首次发布时间中的较早值。迁移前已经删除的记录无法恢复。原有程序的创建来源记为未知，不通过名称或源代码猜测。

| 指标 | 统计口径 |
|---|---|
| 主动使用 DAU、WAU、MAU | 最近 1、7、30 个完整 UTC 日中有卡片操作、安装示例、在管理端创建或修改程序、手动运行、签发或撤销 Agent 授权的工作区。排除后台同步、只读浏览、孤立的 Agent API 请求和调度器执行。|
| 周沉默、回流 | 上周主动、本周未主动的账号数及其占上周主动账号的比例。回流要求本周主动、上周沉默、再往前 16 天内有过主动使用。|
| 自动产出 | 非已知示例的定时或 Webhook 任务成功提交活跃卡片，或排入带设备路由的通知。重复写入相同内容也可能计数。无法证明用户已看到或需要该结果。|
| 第 N 日留存 | 从开始采集后首次登录的账号中，取登录日期后第 N 个 UTC 日已结束的账号，分别看该日主动使用和自动产出的比例。趋势横轴按观察日，概览对最近 30 个已成熟的注册日按人数汇总，不平均各日百分比。N 为 1、7、14、30。|
| 首日激活与来源 | 示例和 Agent 路径分开，可能重叠。首日按精确的 24 小时窗口取已观察满 24 小时的账号。Agent 创建后产出率从Agent 首次创建程序时起算，产出可来自该工作区任一 Agent 程序。首次完成耗时统计成功样本的中位数。|
| 按钮与通知 | 卡片操作是服务端收到的请求，一个操作可能没有匹配任务，也可能触发多个任务。按钮任务成功率按最终成功与失败数计算。实时活动时长按已登记结束的记录计算。APNs 接受普通通知不能证明送达或点击。|
| 账号和卡片分布 | 以有登录记录、未注销的工作区为基数，零值也分桶。活跃卡片按 cardId 去重，排除暂停、停用、过期及移除。小组件数使用[名额口径](widget-allowance.md)，无法推断实际摆放、尺寸和曝光。设备平台和系统主版本来自注册记录。|
| 成本和收入 | [经营日报导入](analytics-imports.md)支持首次下载来源与店面、会话、崩溃、订阅事件、实收和成本。导入是可选的，注册和下载的同日总数比值无法逐用户归因。|
| 资源和延迟 | 见[分钟采样说明](ops-metrics.md)。账号用量是脚本墙钟时间和请求量，无法据此直接推算按套餐划分的 CPU 用量。|

未满统计窗口、没有分母、缺失日报和旧版没有的字段以空值展示。操作次数和首次时间与账号关联。删除账号后不再进入重新查询的注册批次，可能产生幸存偏差。每日汇总为当时的快照，不重写先前留存数据。

## 隐私和留存

- [查询](../server/internal/store/stats.sql)在只读一致性快照中逐个绑定工作区，并保留行级安全策略。连接角色不能是超级用户或拥有 BYPASSRLS。默认沿用托管版数据库地址，可用 `ORBIPIN_DATABASE_URL` 指向独立测试库。
- 按账号隔离的每日计数保留当前和此前 62 个 UTC 日，首次时间随账号删除。匿名注销计数仅保存按日总数。资源用量保留当前和此前 30 天，主机样本约 72 小时。报告不含账号标识、卡片内容、脚本、URL、令牌、请求参数或错误原文。命令本身不落盘。小样本汇总仍应仅供维护者查看。
- 删除账号后，下一次查询不再包含该账号。删除程序也可能级联清除任务。普通历史记录约保留三天，高频日志可能更早被清理。报告只统计查询时仍保存的记录，不能作为计费账本。
- 每次成功生成日报后，脚本清理距报告日期已满 30 天的旧日报。已导出的汇总不会因账号删除而重新计算。跨日对比应使用 `window`，多个自然日的人数相加不能得到周活人数。
