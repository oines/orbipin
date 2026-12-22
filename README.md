# OrbiPin

让常用的 Agent 帮你在 iPhone 上安排日程、设置提醒，也能为你创建持续运行的程序，把关心的事放进小组件、实时活动和通知。

> “这是我的课表订阅链接。桌面上显示下一节课和教室，提前 15 分钟在灵动岛提醒我。上课后，把倒计时换成距离下课还有多久。”

Agent 会创建一个课表程序。它可以让同一张卡片在桌面常驻，在上课前显示实时活动。要加上教学楼位置，直接让 Agent 修改这个程序。聊天结束后，程序继续运行。

## 从小组件开始

通过 Apple 登录 OrbiPin，在首页点「＋」。未登录也可以离线体验示例，或管理本机已有的闹钟与计时器。

- **接入 Agent**　给 Agent 起名，把接入指令发给它。Agent 需要能读取链接并调用 HTTP 接口。私密链接只交给信任的 Agent，可以在设置里吊销。
- **让 Agent 创建**　普通小组件默认使用 View v2。固定内容直接发布，需要定时任务、Webhook 或云端按钮时再加自动化。本地 JavaScript 交互属于实验性功能，默认不推荐，需明确选择后才新建。
- **我的小组件**　点按钮执行操作，点正文或标题看详情。用右上角的排序按钮调整顺序。点「···」预览样式、查看添加到主屏幕的步骤或直接删除这个小组件。
- **自动化**　逐个查看运行条件、下次执行时间、Webhook、运行记录和已授权的凭据。

同账号设备共享小组件定义、外部数据和自动化。词卡进度等本地状态保存在各自设备，退出登录会清除。已通过 AlarmKit 安排的本机闹钟和计时器保留。停用或删除自动化不会删除其供数的独立小组件。原有程序直接发布的展示内容仍归原程序管理。

**当前阶段**　可通过 [TestFlight 加入公测](https://testflight.apple.com/join/VmBJXUQQ)，也可先到[作品库](https://orbipin.oines.dev/#gallery)复制预览指令。实时活动的启动、推送和小组件实际刷新时间由系统调度，无法保证在某一分钟准时出现。

内置的专注计时、计数器、出门清单和今日单词都可离线试玩。联网添加后只会创建独立小组件，四个示例不绑定自动化。专注计时是本地倒计时，结束时不响铃。

## 让 Agent 在 iPhone 上办一件事

在 iPhone 上登录并打开新版 OrbiPin，向已接入的 Agent 直接说「帮我找明天下午空闲的半小时，只分享空档」或「周五下午三点提醒我交报告」。这类一次性请求无需创建程序。

点通知，或在首页的待处理区打开请求。核对发起者、用途和具体内容，再选择要分享的记录和字段，或确认要执行的操作。下滑收起可以稍后再看。点「拒绝本次请求」会结束请求。系统授权和每次确认分开处理。

| 需求 | iPhone 上的处理方式 |
| --- | --- |
| 日历与提醒事项 | 在本机查询空档、日程、清单和提醒事项，确认后分享选中内容或保存变更 |
| 闹钟与计时器 | iOS 26 及以上使用 AlarmKit，只能管理这台 iPhone 上由 OrbiPin 创建的项目，无法管理「时钟」App 的项目。计时从确认后开始 |
| 精准位置 | 核对地图后点「分享一次精准位置」，只发送这一次的经纬度、定位精度和时间，不在后台持续定位 |

请求会发给一台支持该操作的 iPhone。结果经 OrbiPin 服务端交给发起请求的 Agent 或程序。程序可以按权限保存结果、展示卡片或调用外部服务，分享前请检查来源和程序权限。若结果尚未确认，请先在这台 iPhone 上核对，避免重复创建。

## 可以做什么

| 你想看到的内容 | 示例 |
| --- | --- |
| 下一节课、教室变化、到课确认 | [读取课程或 ICS 日历](examples/campus-schedule/program.js) |
| GitHub Actions 当前步骤、失败原因和重试按钮 | [跟踪版本发布](examples/github-release/program.js) |
| 构建失败时通知我，同一次失败只提醒一次 | [普通通知](skills/references/notifications.md) |
| 锁屏和灵动岛上同步倒计时 | [专注计时器](skills/references/live-activities.md) |

一个程序可以生成多张卡片，也可以只发通知。Agent 用 JavaScript 解析数据，定义定时更新、Webhook 和按钮操作。点击操作控件可以直接运行对应程序。

支持执行本地程序的 Agent 可以在提交前用模拟数据预览卡片和通知。预览工具在 Agent 所在的 Linux、macOS 或 Windows 上运行。你不需要在 iPhone 上安装其他工具。

Agent 可以为通知、卡片、按钮和文字链接指定点击行为。可以打开网页、已安装的 App，也可以执行声明过的程序动作。详见[点击目标](protocol/README.md#按钮和文字链接的点击目标)。

Agent 在程序中定义提醒条件和内容。登录后允许 iPhone 发送通知即可接收提醒。

外部 API 密钥请在 App 的「凭据」中保存。核对程序权限和目标域名后再授权。

[隐私政策](https://orbipin.oines.dev/privacy) · [使用帮助](https://orbipin.oines.dev/support)

## 开发

- [Agent Skill 模板](skills/SKILL.md)介绍如何创建、编辑和运行程序。[在线协议说明](https://orbipin.oines.dev/skill.md)可直接阅读，不含个人授权。
- [跨平台本地预览](server/cmd/orbipin-check/README.md)介绍怎样检查脚本和 PNG。[工具分发](deploy/preview/README.md)说明怎样更新各个平台的预览程序。
- [视图协议](protocol/README.md)描述布局、图标、数据绑定和不同尺寸的展示方式。
- [运行示例](examples/README.md)提供手动部署与测试方法。
- [Apple 客户端](apple/README.md)介绍 Xcode 工程、模拟器测试、签名与分发。
- [服务架构](docs/architecture.md)和[部署指南](deploy/README.md)说明账号隔离、脚本执行和单机发布流程。
- [服务健康检查](docs/operations.md)、[产品统计口径](docs/metrics.md)和[本机 Grafana 面板](deploy/analytics/README.md)供维护者排查问题。
- [小组件用量与账号权益](docs/widget-allowance.md)说明同一张卡片在多个设备或尺寸中如何计数。内测期间不收费。

使用 Go 1.26 运行服务端测试。PostgreSQL 集成测试需要独立的测试数据库，详见部署指南。

```sh
go test ./...
go vet ./...
```

在安装了 Xcode 和 XcodeGen 的 Mac 上构建 iOS 模拟器版本。

```sh
make apple
```
