# iOS 本机系统操作

## 入口与边界

本机小组件在 `operations` 声明具体操作名。用户点击按钮或切换开关后，`onAction(ctx)` 可以逐个调用 `await ctx.system(type, params)`。例如，一个「完成待办」按钮需要 `reminder.complete`，传入从本机查询获得的 `id`。渲染和离线预览不会执行系统操作。用户在设置里给 OrbiPin 授权，发起一次远程请求仍需要审批。

- `GET /api/v1/capabilities` 返回按操作名索引的目录，`GET /api/v1/capabilities/{group}` 返回该组的参数、必填字段和限制。静态目录共 78 项。
- `remote` 表示能否通过设备请求协议发起。`available` 表示服务端已找到登记支持这类请求的设备，不代表设备已经授权。只有原有 28 种操作可以提交到 `POST /api/v1/requests`。详见[设备请求](requests.md)。
- `local` 表示该构建是否接受本地操作声明。新增 50 项只供本机交互使用，其中 12 项依赖 WeatherKit、HealthKit 和 HomeKit 签名。当前默认配置允许声明 78 项。操作被禁用时查看 `unavailable`。
- `minIOS` 是最低系统版本。`foreground` 为真时，操作需要在 OrbiPin 前台执行。需要选择器或分享面板的操作还要求可用的前台窗口。桌面按钮可以先打开相应详情，再让用户点击。权限未授予时在「设置 → 权限」申请，执行器不会在后台弹授权框。
- `permission` 是所需授权类别。设备型号、系统服务、已安装的语言模型、媒体库、配件状态等仍可能导致操作不可用。可用性、权限和一次实际调用的结果不能相互替代。
- 本机每次调用接受一个参数对象，返回一个 JSON 值。远程批量参数 `items` 不适用于本地。每次交互要等待上一步完成，再发起下一步。失败时处理拒绝的 Promise。发送邮件、打电话、打开快捷指令等系统交接不能用来推断最终送达或完成。

## 操作清单

原有日历 6 项、提醒事项 9 项、闹钟 6 项、计时器 6 项、位置 1 项沿用原名和参数。事件和提醒事项要求 EventKit 完全访问，修改前检查目标是否仍可用。闹钟和计时器要求 iOS 26 及以上，只管理本机 OrbiPin 的项目。本地 `location.get` 仅在前台请求一次精准位置，返回经纬度、水平精度和时间。远程位置请求另有地图预览和确认流程。

| 组 | 本地操作 | 参数与结果 |
| --- | --- | --- |
| device | `device.info`、`device.battery`、`device.network`、`device.storage` | 系统版本与通用型号、电量（未知为 null）与充电状态、网络路径状态。存储容量只在本机原生弹窗显示，JS 仅收到 `displayed`。 |
| interaction | `clipboard.copy`、`clipboard.paste`、`haptics.play` | 复制 `text`。粘贴需用户点击系统粘贴控件。反馈 `style` 可选 light、medium、heavy、success、warning、error，设备决定实际反馈。 |
| maps | `maps.geocode`、`maps.reverse`、`maps.search`、`maps.route` | 地址 `address` 与坐标 `latitude, longitude` 互查，周边搜索另传 `query`，可指定 `radius`（米）与 `limit`。路线传 `fromLatitude, fromLongitude, toLatitude, toLongitude`，可选 walking 或 driving，返回米数与预计秒数。显式坐标无需读取本机位置。 |
| weather | `weather.current`、`weather.hourly`、`weather.daily` | 对指定坐标获取天气，最多 24 小时或 10 天。返回 `data` 与 Apple Weather 的 `attribution`。需要 WeatherKit。 |
| health | `health.query`、`health.statistics`、`health.workouts`、`health.water` | 时间范围 `from, to` 用 RFC 3339。指标 `metric` 可选 steps、distance、energy、heartRate、water。心率取平均值，其他取总量。饮水写入传 `milliliters` 和可选 `at`。需要 HealthKit。 |
| files | `photos.pick`、`camera.capture`、`files.pick`、`files.export`、`share.present` | 选择一张照片、拍摄、选择一个文件、导出指定 `filename`、分享 `text` 或 `reference`。选择和发送由用户完成。 |
| vision | `vision.ocr`、`vision.scan`、`vision.qr` | 对图片识别文本或条码，或把 `text` 编码成 PNG。扫码可以先调用拍照或选图。 |
| communication | `contacts.pick`、`phone.dial`、`messages.compose`、`mail.compose` | 选择一个联系人，读取姓名、电话和邮箱。拨号传 `number`，短信与邮件传 `recipients` 数组和 `text`，邮件另传 `subject`。系统处理确认和发送。 |
| music | `music.current`、`music.search`、`music.play`、`music.pause`、`music.skip` | 控制系统音乐播放器。用 `query` 搜索已授权媒体资料库，播放可传返回的歌曲 `id`，切歌 `direction` 为 next 或 previous。无法读取其他应用任意音频。 |
| home | `home.accessories`、`home.read`、`home.write`、`home.scenes`、`home.run` | 读取配件及特征，按特征 `id` 读取或写入数值 `value`，按场景 `id` 执行场景。需要 HomeKit。 |
| bluetooth | `bluetooth.discover`、`bluetooth.connect`、`bluetooth.read`、`bluetooth.write` | 先用服务 UUID `service` 扫描 5 秒，只可使用本小组件发现的外设 `id`。读写另传 `service, characteristic`，写入传 `hex`，只支持有响应写入且长度受外设限制。 |
| intelligence | `intelligence.generate`、`intelligence.translate`、`intelligence.transcribe` | 文本生成传 `prompt`，要求 iOS 26 和可用的 Apple Intelligence 模型。翻译传 `text, source, target`，用 BCP 47 语言标识，要求 iOS 18。转录用本机离线语音识别，输入 M4A 文件，可指定 `locale`。 |
| shortcuts | `shortcuts.run` | 按 `name` 打开快捷指令，可附带 `text`。只返回是否成功打开。 |
| notifications | `notifications.schedule`、`notifications.cancel` | 安排相对延迟通知，传 `id, title, delaySeconds` 和可选 `body`。同一小组件可用相同 `id` 替换或取消未送达通知。 |

图像和文件存放于本机内存，每个附件最多 2 MiB。原生层返回 `reference`，只供同一小组件在同一进程的 120 秒内使用，超过八个附件时优先淘汰最早的。40 KiB 以内的结果还带 `base64`。识别、转录、导出接受 `reference` 或小型 `base64`，二选一。不要把引用作为长期状态保存。

```js
async function onAction(ctx) {
  if (ctx.action !== "scan") return
  const photo = await ctx.system("photos.pick")
  ctx.state.caption = await ctx.system("vision.ocr", {reference: photo.reference})
}
```

此例需在 `operations` 声明 `photos.pick` 与 `vision.ocr`。仅将所需结果存入状态。JS 状态与单次操作参数各自受 64 KiB 的上限约束。

## 构建和验证

服务端权威目录由 `server/internal/model/capabilities.go` 和 `system_capabilities.go` 维护。修改后执行 `go generate ./server/internal/model`，再执行 `go test ./server/internal/model/...`。iOS 加载随 App 打包的 `SystemCapabilities.json`，并检查系统版本和可选模块。XCTest 的 `SystemCapabilityTests` 核对目录、非法参数、通知 ID 和附件隔离，以及本机二维码生成。

标准 iOS App 目标使用 `ORBIPIN_SYSTEMS=YES`，同时选择 [App 签名声明](../apple/OrbiPinApp/OrbiPinApp+Systems.entitlements)、三个 Swift 编译条件及对应的 Info.plist 用途说明。主应用的开发与分发描述文件必须包含下列三项能力。小组件扩展和 macOS 目标沿用各自签名，不添加这些授权。实际归档后核对嵌入的描述文件、签名和 App 的 Info.plist。

| 模块 | 编译条件 | 签名与用途 |
| --- | --- | --- |
| [WeatherKit](https://developer.apple.com/documentation/bundleresources/entitlements/com.apple.developer.weatherkit) | `ORBIPIN_WEATHER` | `com.apple.developer.weatherkit`。展示内容时遵守 [Apple Weather 署名要求](https://developer.apple.com/documentation/weatherkit/weatherattribution)。 |
| [HealthKit](https://developer.apple.com/documentation/bundleresources/entitlements/com.apple.developer.healthkit) | `ORBIPIN_HEALTH` | `com.apple.developer.healthkit`、`NSHealthShareUsageDescription` 与 `NSHealthUpdateUsageDescription`。按类型授权。[HealthKit 不透露具体读取授权状态](https://developer.apple.com/documentation/healthkit/authorizing-access-to-health-data)，空数据不能据此判定被拒绝。 |
| [HomeKit](https://developer.apple.com/documentation/bundleresources/entitlements/com.apple.developer.homekit) | `ORBIPIN_HOME` | `com.apple.developer.homekit` 与 `NSHomeKitUsageDescription`。首次在权限页请求后才能访问家庭数据。 |

仅在兼容缺少这三项签名的旧构建时，给 `xcodebuild` 传入 `ORBIPIN_SYSTEMS=NO` 选择原签名声明和 66 项本机操作。若部署环境仅支持旧构建，给服务端和离线校验器的 Go 构建参数加入 `-ldflags '-X github.com/orbipin/orbipin/server/internal/model.signedSystemGroups='`。此参数只影响本地小组件声明校验，不能新增远程调用权限。

健康或家庭小组件只可在前台由用户操作。先在「设置 → 权限」分别授权。健康读取按类型在系统「健康」管理。为防止向外发送敏感数据，含健康、家庭或设备存储操作的小组件不能声明网络域名，不能将健康和家庭混在一起，只可组合设备状态和触觉反馈。此限制同时由服务端和客户端执行。

设备存储依据 [Apple 必填用途 85F4.1](https://developer.apple.com/documentation/bundleresources/app-privacy-configuration/nsprivacyaccessedapitypes/nsprivacyaccessedapitypereasons) 仅用于向用户展示本机容量，禁止将容量或衍生指标通过脚本发往网络。真机上的系统授权、蓝牙配件、媒体播放、模型可用性和可选模块须分别验收，模拟器测试不能替代。
