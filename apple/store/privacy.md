# OrbiPin 隐私问卷草稿

核对日期为 2026 年 12 月 23 日。适用于含本机交互小组件、云端自动化及 iPhone 和 iPad 设备请求的候选版。以下是填表建议，尚未代替运营者作出声明。填写前用实际归档的隐私报告、线上数据流和供应商设置复核，覆盖同一 App 记录下的所有平台及扩展。

## 在 App Store Connect 填写

在「App 隐私」中填写[隐私政策网址](https://orbipin.oines.dev/privacy)。技术支持网址填在版本页面，使用[帮助页面](https://orbipin.oines.dev/support)。用户隐私选择网址可选，若使用[权限和账号删除说明](https://orbipin.oines.dev/privacy#delete)，先确认各语言均能直达相应章节。参见 [Apple 的隐私信息填写步骤](https://developer.apple.com/cn/help/app-store-connect/manage-app-information/manage-app-privacy/)。

**是否从 App 收集数据？选「是」。** 用户登录后，OrbiPin 会长期保存账号、设备、小组件和自动化信息。四个内置示例均可离线试用，试用进度临时保存在本机。联网登录后点「添加」会把小组件定义保存到账号，不会创建或绑定自动化。添加后，单词进度、计数、勾选和专注倒计时保存在各自设备上。旧版已安装的云端示例及其数据不会自动替换，仍按原有自动化规则处理。

### 建议申报的数据

这些是[当前隐私清单](../OrbiPinShared/PrivacyInfo.xcprivacy)和现有实现支持的答案。英文名称可直接对应后台选项。

| 数据类型 | 用途 | 关联用户 | 跟踪 | 对应数据 |
| --- | --- | --- | --- | --- |
| 联系信息 → 姓名（Name） | App 功能 | 是 | 否 | 用户确认分享日程时，选中的组织者、受邀人姓名 |
| 位置 → 精准位置（Precise Location） | App 功能 | 是 | 否 | 单次分享的经纬度、水平精度和采集时间，以及可用时的地址和地图快照。日程地点及区域提醒也可能包含坐标 |
| 标识符 → 用户 ID（User ID） | App 功能、分析 | 是 | 否 | Apple 登录标识的哈希、工作区标识，按账号计算首次使用等指标 |
| 标识符 → 设备 ID（Device ID） | App 功能 | 是 | 否 | 注册设备标识、应用和小组件推送令牌、实时活动令牌 |
| 用户内容 → 其他用户内容（Other User Content） | App 功能 | 是 | 否 | 小组件脚本、共享数据、云端自动化、配置、云端交互参数、通知文案、请求说明与结果。包括所选日程、空闲时段、提醒事项、OrbiPin 闹钟和计时器 |
| 使用数据 → 产品交互（Product Interaction） | App 功能、分析 | 是 | 否 | 接入 Agent、添加小组件或触发云端动作、任务运行、设备最近活跃时间 |
| 诊断 → 其他诊断数据（Other Diagnostic Data） | App 功能 | 是 | 否 | 与任务或设备相关的错误、投递状态及故障排查记录 |

用途对应 App Functionality 和 Analytics。虽然日报只保存汇总结果，参与计算的原始记录仍按账号组织。哈希标识仍能找回工作区，按关联用户处理。若另用诊断记录分析用户行为或功能采用率，应补相应用途并同步清单。可核对[登录与删除](../../server/internal/api/account.go)、[数据库](../../server/internal/store/postgres.sql)、[统计查询](../../server/internal/store/stats.sql)和[日志字段](../../server/internal/api/middleware.go)。

### 设备请求的申报依据

用户打开请求后可在本机预览。点「分享一次精准位置」或确认其他操作时，主 App 向托管服务回传结果。请求输入和结果关联工作区，服务端加密保存，通常在创建约 24 小时后清理。数据离开设备并保留用于后续取回，即使逐次确认或仅分享一次，仍按收集申报。请对照 [Apple 数据类别和可选披露规则](https://developer.apple.com/app-store/app-privacy-details/)与[隐私清单字段](https://developer.apple.com/documentation/bundleresources/app-privacy-configuration/nsprivacycollecteddatatypes/nsprivacycollecteddatatype)复核。

核对[日程字段](../OrbiPinApp/Sources/NativeCalendar.swift)、[单次定位](../OrbiPinApp/Sources/Requests/RequestLocation.swift)、[回执暂存](../OrbiPinApp/Sources/Requests/RequestJournal.swift)和[请求存储](../../server/internal/store/requests.go)。请求结果交给发起的 Agent 或发起请求时的自动化。自动化可能按权限另存数据、更新小组件或调用外部服务。这些副本各有保留规则。请求推送默认只含通用文案和编号。若在 iPhone 开启「在通知中批准简单请求」，符合条件的单项日程、提醒事项、闹钟和计时器请求会将发起者名称、标题和时间发给 APNs，可能显示在锁屏。普通通知、小组件和实时活动也可能显示用户内容。

### 本机和云端的界限

- [本机运行时](../OrbiPinCore/Sources/WidgetRuntime.swift)在设备上执行从工作区同步的 JavaScript。云端保存脚本、输入和只读展示快照。交互进度与当前布局共同保存在本机，退出登录时清除。脚本只能同步处理传入的数据，无法调用系统操作、访问网络或加载远程图片。
- 用户主动轻点链接时，系统会将地址交给目标 App 或浏览器。核实 URL 中没有私密信息。普通静态卡片和自动化输出可能加载外部图片，检查图片服务器实际收到和保留的内容。
- 日历、提醒事项、闹钟、计时器和定位须由符合条件的设备单独审核，详见[设备操作目录](../../docs/system-apis.md)。地图快照与地址查询可能由系统地图服务处理。核实[Apple 对数据收集的定义](https://developer.apple.com/app-store/app-privacy-details/)，分别核对仅在设备上处理的数据和离开设备后保留的数据。

### 提交前逐项核实

| 相关选项 | 当前判断与复核动作 |
| --- | --- |
| 联系信息、联系人、客户支持 | Apple 登录没有请求姓名或邮箱。日程人员字段仅取显示姓名。核对真实日历账号是否把邮件地址当作显示名返回，以及是否存在独立的邮箱、地址或关系数据采集。若引入应用内工单、自动附带用户邮箱或诊断附件，核对「客户支持」「电子邮件地址」等类别。 |
| 其他数据类型（Other Data Types） | 持久化的第三方 API 密钥会加密保存。确认具体凭据和其他专用输入是否全部属于已列类别。若存在无法归入已有类别的持久数据，补选本项、App 功能、关联用户、无跟踪，并同步清单。 |
| IP 地址、位置、性能 | 复核 Cloudflare、安全日志、主机及外部图片服务实际留存。按 IP 的实际用途判断设备标识、诊断或位置等类别。服务端记录请求耗时，核查是否额外采集客户端启动、卡顿或能耗等性能指标。 |
| 崩溃数据、Apple 提供的分析 | 单独盘点是否从 Apple 服务导入、保存或关联用户级崩溃、反馈与诊断。仅由 Apple 采集且开发者未收集的数据无需代为申报。区分 TestFlight 反馈和正式版数据流。 |
| 文本、图片、消息、健康、财务等 | 通用自由文本按其他用户内容申报。核对自动化按用户授权发送到外部服务的内容，以及由开发者或合作方保存的部分，再按类型申报。另核实地址和地图快照是否涉及单独申报。 |
| 广告、购买、浏览历史、搜索历史、产品个性化 | 当前无广告、内购、跨应用广告归因、搜索历史或推荐系统。用户为自己配置小组件。核实供应商无广告匹配、数据经纪或额外网站行为分析，再确认无跟踪。 |

Apple 以数据是否离开设备并被保留超过处理实时请求所需的时间判断收集。可选披露须同时满足全部条件，包括不跟踪、不用于广告或其他目的、低频可选且非核心功能，以及用户在明确展示身份与提交内容的界面上逐次主动提供。持续同步、持续采集和程序运行记录要正常披露。详见 [Apple 数据类别、可选披露和跟踪定义](https://developer.apple.com/app-store/app-privacy-details/)。

## 发布前验收

- [ ] 核实请求确认页是否明确显示接收者、用途和将分享的内容，包括第三方 AI 和程序可能接触的外部服务。分别测试拒绝、撤回、下滑收起、权限关闭、过期和部分完成。确认拒绝后不上传预览数据，撤销访问后提醒用户已保存的日历等变更仍然有效。
- [ ] 审核说明中区分外部 Agent、云端脚本和下载到本机执行的 JavaScript。对照 [Apple 审核指南 2.5.2](https://developer.apple.com/app-store/review/guidelines/#software-requirements) 和 [4.7](https://developer.apple.com/app-store/review/guidelines/#third-party-software)核实适用性。如属于该节涵盖的软件，核实提供原生能力所需的 Apple 事先许可和逐次共享同意。
- [ ] 确认个人运营者的真实身份、支持与隐私邮箱 `lky02@icloud.com`、实际服务区域、保留规则和权利请求路径已在中英文页面中准确说明。用未登录设备打开两个网址并验证联系方式。公开问题区不接收私密链接或日志。
- [ ] 数据经 Cloudflare 代理，生产服务与数据库部署于美国洛杉矶的 Akamai 云主机。核实各处理方的数据使用与留存、受托条款和目标地区的跨境要求。避免把单一主机位置表述成所有第三方都只在美国处理数据。
- [ ] 核对用户将私密指令交给自选 Agent 前已看到访问范围、共享风险及吊销方式。Agent 能读写工作区里的小组件和自动化并读取运行记录。吊销访问后，已有自动化仍会运行。自动化调用外部 API、用户主动打开链接、设备拉取远程图片和授予凭据访问权是不同的数据流。原生通知授权无法覆盖向第三方 AI 共享个人数据所需的许可。参见 [Apple 审核指南 5.1](https://developer.apple.com/cn/app-store/review/guidelines/#privacy)。
- [ ] 拒绝通知后仍能添加和操作示例。检查 APNs 和锁屏内容，避免密钥或敏感个人信息。用专用测试账号确认删除工作区、使旧 Agent 与设备令牌失效、处理 Apple 授权撤销，并复核已生成的日志和备份何时轮换。
- [ ] 在 Xcode Organizer 检查候选 App 和小组件的隐私报告、第三方依赖和 UserDefaults 用途。确认后台问卷与最终实现一致后再发布。任一方新增数据用途、SDK、计费或 AI 服务时重新审查。
