# Apple 平台能力核对

下表记录平台能力和客户端采用的展示策略。本机脚本只输出 View v2 小组件布局，其图片仅允许使用内置资源。实时活动和允许使用远程图片的卡片走独立的云端展示流程。模拟器验证范围与待真机验收项目分别列在文末。

## 交互（小组件 / 实时活动）

来源：[Adding interactivity to widgets and Live Activities](https://developer.apple.com/documentation/widgetkit/adding-interactivity-to-widgets-and-live-activities)

| 结论 | 状态 |
| --- | --- |
| 小组件和 Live Activity 支持 `Button` / `Toggle`，可在不打开 App 界面的情况下执行功能 | 文档已确认 |
| 支持交互的小组件尺寸：`systemSmall`、`systemMedium`、`systemLarge`、`systemExtraLarge`、`systemExtraLargePortrait`；iPhone/iPad 上 `accessoryCircular`、`accessoryRectangular` | 文档已确认 |
| Live Activity 可在展开态与锁屏态放置按钮或开关 | 文档已确认 |
| 设备锁定时按钮/开关不可用，需认证解锁后才会执行 | 文档已确认 |
| 小组件交互使用 `AppIntent`，默认在小组件扩展进程执行；Live Activity 交互使用 `LiveActivityIntent`，在 App 进程执行 | 文档已确认 |
| `perform()` 返回后系统重载小组件 Timeline；按钮没有保持按下状态，开/关语义用 `Toggle` | 文档已确认 |
| `Toggle` 乐观更新，需以本机状态或云端结果校正，并处理超时/失败 | 文档已确认 |
| Mac 上点击 iPhone 小组件按钮会转发到 iPhone 执行，再同步 Timeline 回来，延迟更明显；`invalidatableContent(_:)` 用于等待态 | 文档已确认 |
| 打开 App 应使用 `Link` / `widgetURL`，而非按钮 | 文档已确认 |
| Controls（控制中心 / 锁屏 / Action button）同样基于 App Intents；本次版本不实现 | 文档已确认能力存在 |

## 推送

### WidgetKit 推送

来源：[Updating widgets with WidgetKit push notifications](https://developer.apple.com/documentation/widgetkit/updating-widgets-with-widgetkit-push-notifications)

- 请求头：`apns-push-type: widgets`，`apns-topic: <bundleID>.push-type.widgets`
- Payload：`{"aps": {"content-changed": true}}`
- 推送只是让 WidgetKit 重载 Timeline，扩展被唤醒后自行拉取数据；无实时送达保证，系统受预算限制。
- 需要在小组件扩展 target 启用推送能力，并通过 `WidgetPushHandler` 获取 Token（不能用 UserNotifications 为小组件注册）。

### ActivityKit 推送

来源：[Starting and updating Live Activities with ActivityKit push notifications](https://developer.apple.com/documentation/activitykit/starting-and-updating-live-activities-with-activitykit-push-notifications)

- 请求头：`apns-push-type: liveactivity`，`apns-topic: <bundleID>.push-type.liveactivity`，`apns-priority: 5` 或 `10`
- `aps` 内 `timestamp` 为 Unix 秒；更新 / 结束分别设置 `event: update` / `end`；`content-state` 必须与 `ActivityAttributes.ContentState` 的默认 JSON 编码一致（不得使用自定义 JSON 编码策略）。
- 启动：`event: start`，包含 `attributes-type`、`attributes`、`content-state`；文档建议包含 `alert`；iOS 18+ 可附加 `input-push-token: 1` 以接收新的更新 Token。
- 更新 Token：从 `activity.pushTokenUpdates` 异步获取，可能变化；启动 Token：从 `Activity.pushToStartTokenUpdates` 获取（iOS 17.2+ 才支持推送启动）。
- 推送结束时系统唤醒小组件扩展渲染 UI。
- 服务端无法保证送达；过期的 Live Activity 推送会被系统忽略。

### Live Activity 数据约束

来源：[Displaying live data with Live Activities](https://developer.apple.com/documentation/activitykit/displaying-live-data-with-live-activities)

- 静态属性与动态数据的合计大小不能超过 **4 KB**（含更新与推送数据）。
- 文档同时说明 Live Activity 最长活跃 8 小时，之后系统结束并从灵动岛移除，锁屏上最多再保留 4 小时。

## APNs 连接

来源：[Establishing a token-based connection to APNs](https://developer.apple.com/documentation/usernotifications/establishing-a-token-based-connection-to-apns)、[Sending notification requests to APNs](https://developer.apple.com/documentation/usernotifications/sending-notification-requests-to-apns)

- 使用 HTTP/2 + TLS 1.2+；开发服务器与生产服务器分开；端口 443 或 2197。
- Token-based 认证：JWT 头 `alg: ES256`、`kid: <KeyID>`；载荷 `iss: <TeamID>`、`iat: <unix 秒>`；用 `.p8` 私钥签名。
- Token 刷新：文档要求不快于每 20 分钟、不慢于每 60 分钟；实现取 45 分钟。
- 请求体最大 **4096 字节**，不可压缩。
- 设备 Token 注册接口与请求头细节以官方文档为准；本实现严格依赖上述字段。

## 展示面与渲染能力

核对来源（2026-12-17 复核）：

- [Widgets HIG](https://developer.apple.com/design/human-interface-guidelines/widgets)（页面标注 2026-10-13）
- [Live Activities HIG](https://developer.apple.com/design/human-interface-guidelines/live-activities)（2026-10-13）
- [SwiftUI views for widgets](https://developer.apple.com/documentation/widgetkit/swiftui-views)
- [Creating a widget extension](https://developer.apple.com/documentation/widgetkit/creating-a-widget-extension)
- [Displaying dynamic dates in widgets](https://developer.apple.com/documentation/widgetkit/displaying-dynamic-dates)
- [Displaying live data with Live Activities](https://developer.apple.com/documentation/activitykit/displaying-live-data-with-live-activities)
- [Adding interactivity to widgets and Live Activities](https://developer.apple.com/documentation/widgetkit/adding-interactivity-to-widgets-and-live-activities)
- [Linking to specific app scenes from your widget or Live Activity](https://developer.apple.com/documentation/widgetkit/linking-to-specific-app-scenes-from-your-widget-or-live-activity)
- 本地 SDK 核对：Xcode 26.3 / iPhoneOS 26.2 SDK `WidgetKit`、`ActivityKit`、`SwiftUICore` swiftinterface。

### 小组件尺寸与锁屏形态

来源：Widgets HIG + SDK `WidgetFamily` + SwiftUI views for widgets。

| 结论 | 状态 |
| --- | --- |
| 系统尺寸：`systemSmall`、`systemMedium`、`systemLarge` 支持 iPhone/iPad/Mac/Vision Pro；`systemExtraLarge` 仅在 iPad/Mac/Vision Pro 支持，**iPhone 不支持** | 文档 + SDK 已确认 |
| `systemExtraLargePortrait` 仅 visionOS；`accessoryCorner` 仅 watchOS（本产品未实现） | SDK 已确认 |
| 锁屏 accessory 尺寸：`accessoryCircular`、`accessoryRectangular`、`accessoryInline`（iPhone/iPad 锁屏；Watch 另有使用） | 文档 + SDK 已确认 |
| WidgetKit 支持的 SwiftUI 视图包括 `Text`、`Image`、`Button`、`Toggle`、`Label`、`Link`、`HStack`/`VStack`/`ZStack`、`LazyVGrid`/`GridItem`、`Spacer`、`Divider`、图形（`Rectangle`/`RoundedRectangle`/`Circle`/`Capsule`/`Path`/`Shape`）、`GroupBox`、`GeometryReader`、`Canvas` 等；不能用 `UIViewRepresentable`/`NSViewRepresentable` 包装的 UIKit/AppKit 视图；不支持滚动列表与文本输入 | 文档已确认 |
| 渲染模式：系统小组件支持 full-color / accented（主屏着色/清晰风格）；锁屏小组件为 vibrant（去饱和单色）渲染；Mac 桌面也使用 vibrant | 文档已确认 |
| 系统可将 iPhone 的 Live Activity 镜像到 Mac 菜单栏，使用 compact 或锁屏布局。OrbiPin 只为旧文档保留 `menuBar` 布局的解码和离线预览。 | SDK + Live Activities HIG 已确认 |
| 锁屏 accessory 小组件的 `accessoryCircular`/`accessoryRectangular` 在 iPhone/iPad 上支持交互；`accessoryInline` 仅支持单行 `Label`/`Text` 形态，不适配任意视图树 | 文档已确认 |

### Live Activity / 灵动岛

来源：Live Activities HIG、Displaying live data with Live Activities、ActivityKit SDK。

| 结论 | 状态 |
| --- | --- |
| App 必须支持全部呈现：Lock Screen、compact（leading/trailing 两个独立元素）、minimal（多活动/StandBy 顶部，可圆形或椭圆）、expanded（Dynamic Island 的 leading/trailing/center/bottom 四区域） | 文档已确认 |
| Lock Screen 呈现是底部横幅；内容高度超过约 **160pt** 时系统可能截断 | 文档已确认 |
| compact / minimal 在受限宽度（如横屏）需适配约 **28pt 圆形**区域；可以只提供 leading，系统自动隐藏空 trailing | 文档已确认 |
| Dynamic Island 内**不能**自定义背景色；过渡/更新动画最长 2 秒；Always-On 低亮度下不自动播放动画 | 文档已确认 |
| Live Activity 沙盒**不能访问网络**或定位；动态数据只能通过 App 内 ActivityKit 更新或 ActivityKit 推送更新 | 文档已确认 |
| Live Activity 图像资源分辨率不得超过对应呈现尺寸，否则可能导致启动失败；无网络 → 本客户端仅使用预取缓存/本地资源，否则显示占位 | 文档已确认 + 本端降级策略 |
| 静态 + 动态数据（含更新与推送）合计 **≤4 KB**；活跃上限 **8 小时**，结束后锁屏最多再保留 **4 小时**（共 12 小时） | 文档已确认 |
| 交互按钮/开关支持于 expanded 与 Lock Screen 呈现（iOS 17+）；compact/minimal 不支持交互 | 文档已确认 |
| 锁屏设备上按钮/开关默认不可用，解锁后才执行 | 文档已确认 |

### 原生动态时间与日期

来源：Displaying dynamic dates in widgets。

| 结论 | 状态 |
| --- | --- |
| `Text(date, style: .relative / .offset / .timer)` 在小组件不在运行时也由系统持续刷新 | 文档已确认 |
| `Text(timerInterval:pauseTime:countsDown:showsHours:)` 由系统按秒刷新倒计时/正计时，无需程序轮询 | 文档 + SDK 已确认 |
| `ProgressView(timerInterval:countsDown:)` 可由系统自动推进进度 | 文档已确认 |
| 本客户端：`timer` → `Text(timerInterval:…)`；`date` 的 `relative`/`offset` → `Text(date, style:)`；`progress`/`gauge`/`sparkline` 使用原生 `ProgressView`/`Gauge`/`Shape` | 已实现 |

### 链接与图片

| 结论 | 状态 |
| --- | --- |
| `Link` 可用于 `systemMedium` 及更大的系统小组件与 Live Activity 展开/锁屏态；`systemSmall` 与 `accessoryRectangular` 由入口通过 `.widgetURL(_:)` 提升主链接；`accessoryCircular`/`accessoryInline` 不支持链接 | 文档已确认 + 本端实现 |
| `widgetURL(_:)` 在整个视图层级只设置一次。使用 `view.onTap.url` 指定整张小组件或实时活动的目标。动作目标通过原生交互控件提交，不能用外部链接伪造。支持独立链接的展示面可用 `link.style` 提供按钮样式 | 本端实现 |
| 普通通知通过 `onTap.actionId` 请求设备提交关联的动作引用，或通过 `onTap.url` 打开地址。点按时由设备处理 HTTP、HTTPS、内网地址、已安装 App 的自定义 URL 或 `orbipin://surface/<id>` 内部卡片。是否有可用的目标应用需在实际设备上验证 | [点击协议](../protocol/README.md#点击打开网址或-app) |
| 小组件无法用 `AsyncImage` 等异步加载远程图片；可在 Timeline 加载阶段由扩展进程请求网络并写入共享容器，再同步读取本地文件渲染 | 文档已确认 + 本端实现 `ImageCache` 预取/降采样/缓存 |
| Live Activity 不可联网；本端仅展示已缓存/本地资源，否则显示占位图（`photo` 符号 + 中性圆角背景） | 文档已确认 + 本端降级策略 |
| 本端无远程图片能力的展示面（`lockScreen*`、灵动岛、`menuBar`）统一显示占位图，不发起请求 | 本端降级策略 |

### 本客户端的展示面能力约束与降级映射

[展示协议](../protocol/README.md)和原生 App 预览以 Apple 客户端的 `OrbiViewCapabilities` 为准。

| 展示面 | 交互（button/toggle） | Link | 远程图片 URL | 单行/折叠 | 其他约束 |
| --- | --- | --- | --- | --- | --- |
| 系统 Widget 四尺寸 | 支持 | 支持 | Timeline 预取缓存，失败/异步不可用显示占位 | 否 | extraLarge 仅 iPad/Mac |
| `lockScreenCircular` | 支持 | 降级静态文本 | 预取缓存/占位 | 是 | 圆形裁切 |
| `lockScreenRectangular` | 支持 | 支持 | 预取缓存/占位 | 否 | vibrant 单色渲染 |
| `lockScreenInline` | 降级静态 | 降级静态 | 占位 | 折叠为单行摘要 | 提取首个文本/计时/日期 + SF Symbol |
| `lockScreen`（Live Activity） | 支持（LockScreen 需解锁） | 支持 | 仅缓存/占位 | 否 | 高度 >160pt 可能截断 |
| `islandMinimal` / `islandCompactLeading` / `islandCompactTrailing` | 降级静态 | 降级静态 | 仅缓存/占位 | 是 | 适配 28pt 受限宽度；trailing 可空 |
| 灵动岛展开四区域 | 支持 | 支持 | 仅缓存/占位 | 否 | 不可自定义背景；无展开区域时回退 Lock Screen |
| `menuBar`（兼容布局） | 静态 | 静态 | 占位 | 是 | 保留 View v2 解码与离线预览 |

## 平台与系统版本（待真机核对）

- Apple 芯片 Mac 上使用 iOS/iPadOS App，可管理卡片和自动化。工程没有独立的 macOS App、Widget 扩展或菜单栏目标。通过连续互通显示的 iPhone 小组件由 iPhone 处理交互。
- Live Activity 动画 ≤2 秒、Always-On 行为、`isDynamicIslandLimitedInWidth`（HIG 提及但当前 iPhoneOS 26.2 SDK swiftinterface 中未找到该环境值）等待真机/新 SDK 核对。
- 工程包含 Apple 登录、App Groups 和推送相关的权益声明。开发团队的签名配置、实际投递、锁屏渲染与交互行为仍需真机验收。
- **SDK 核对**：`WidgetKit` 的 `accessoryCircular` / `accessoryRectangular` / `accessoryInline` 标注为 `@available(macOS, unavailable)`，`systemExtraLarge` 标注为 `@available(iOS 15.0, macOS 14.0, visionOS 26.0)`；`AppIntents.LiveActivityIntent` 标注为 `@available(macOS, unavailable)`。`ActivityKit` 框架虽存在于 macOS SDK，但 `ActivityAttributes` / `Activity` 等类型均标注 `@available(macOS, unavailable)`。

## 模拟器验证记录（2026-12-17）

以下记录来自 iPhone 17 Pro（iOS 26.3）模拟器连接早期本地服务的测试，未覆盖托管版 Apple 登录和真实推送。

- WebSocket 连接后实时刷新，View v2 原语（symbol / 绑定 text / badge / 系统 timer / date / progress / sparkline）正确渲染。
- 锁屏 Live Activity 卡片使用 `lockScreen` 变体渲染，进度条、徽章、按钮均为品牌色；点击按钮触发 `LiveActivityIntent`，Server 收到 `POST /api/v1/actions` 并记录 `action.received`。
- 灵动岛 compact leading 显示 SF Symbol、compact trailing 显示系统倒计时；首次锁屏出现系统 Live Activity 授权提示，允许后正常展示。
- 发现并修复：客户端 `ContentState` 曾编码完整 16 变体 `ViewDocument`（7315 字节 > 4 KB），现通过 `liveActivityView` 裁剪为 `root` + `lockScreen` + 7 个灵动岛变体（样例 3040 字节）。
- 待真机确认：系统小组件上屏后的四尺寸 / 锁屏三形态 vibrant 渲染、Widget 内 `AppIntent` 交互、APNs 推送驱动 Timelines 与 Live Activity 更新、Mac 桌面小组件。

## 真机验收清单

- [ ] 在 iPhone、iPad 及 Apple 芯片 Mac 上的 iOS/iPadOS App 使用同一 Apple 账号登录后同步卡片。另一个账号看不到这些内容
- [ ] 退出或移除设备后，该设备的管理请求、小组件请求和旧连接均失效
- [ ] 删除账号要求再次通过 Apple 验证，原有设备及 Agent 的访问凭据失效
- [ ] 自动化发布的小组件点击后提交动作，匹配触发器时可看到服务端回传的新状态
- [ ] 断网后，词卡翻面和清单勾选由小组件扩展完成。核对在 App 中打开同一卡片时的进度，并检查其他设备上的进度保持独立
- [ ] Toggle 乐观更新后，服务端失败/超时可回退显示
- [ ] iPhone 小组件在 Mac 上交互的延迟与等待态（`invalidatableContent`）
- [ ] Live Activity 推送启动 / 更新 / 结束，`content-state` 与 Swift 模型解码一致
- [ ] Live Activity 4 KB 上限：超限时服务端拒绝并返回明确错误
- [ ] 锁屏态按钮需解锁才执行
- [ ] WidgetKit 推送触发 Timeline 重载
- [ ] APNs Token 刷新与失效处理
- [ ] 系统小组件四尺寸、锁屏三种 accessory 形态实际渲染与 vibrant 模式可读性
- [ ] 灵动岛 minimal / compact 左右 / expanded 四区域独立布局在真机的尺寸与裁切
- [ ] Widget Timeline 远程图片预取、降采样与离线占位
- [ ] `date` 的 `relative`/`offset` 与 `timer` 在锁屏/小组件中持续刷新
- [ ] `ImageCache` 在 App Group 容器中的读写权限（需要正确签名与 App Group entitlement）
