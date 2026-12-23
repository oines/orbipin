# iPhone 和 iPad 设备操作

已接入的 Agent 和获得 `permissions.requests` 的云端自动化可请求设备查询或修改日程、提醒事项、闹钟与计时器，或分享一次精准位置。请求在主 App 中审核。小组件脚本只能处理传入的数据和本机交互状态，不能执行这些操作。

## 查找可用操作

Agent 先调用 `GET /api/v1/capabilities`。返回的 `operations` 按操作名索引。再按 `reference` 读取 `GET /api/v1/capabilities/{group}`，取得参数类型、必填字段、批量支持和示例。目录中的 `available` 表示有设备登记支持该操作。设备是否在线、系统是否授权、用户是否批准本次请求，需要分别判断。

| 分组 | 操作名 | 范围 |
| --- | --- | --- |
| `calendar` | `calendar.list`、`calendar.events.query`、`calendar.availability`、`calendar.event.create`、`calendar.event.update`、`calendar.event.delete` | 查询日历、日程或空档，确认后保存变更。只需要空闲时间时优先使用 `calendar.availability` |
| `reminders` | `reminders.lists`、`reminders.list.create`、`reminders.list.update`、`reminders.list.delete`、`reminders.query`、`reminder.create`、`reminder.update`、`reminder.complete`、`reminder.delete` | 查询和管理清单及事项。删除清单会同时删除其中的事项 |
| `alarms` | `alarms.list`、`alarm.create`、`alarm.update`、`alarm.cancel`、`alarm.stop`、`alarm.snooze` | iOS/iPadOS 26 起，只管理当前设备上由 OrbiPin 安排的闹钟 |
| `timers` | `timers.list`、`timer.start`、`timer.pause`、`timer.resume`、`timer.cancel`、`timer.stop` | 同样使用 AlarmKit。计时从批准时开始，能执行的操作取决于计时器当前状态 |
| `location` | `location.get` | 在前台核对地图后分享一次定位，详见[精准位置](requests.md#精准位置) |

## 发起与确认

每个请求都需要独立的 `key` 和能说明用途的 `reason`。时间戳要带时区。需要修改已有项目时，先用同一发起者查询最新 ID，使用原设备返回的标识。一次操作用 `params`，目录标有 `batch: true` 时可改用 `items` 传 1 到 100 项。

```http
POST /api/v1/requests
Content-Type: application/json

{"key":"report-2027-01-01","type":"reminder.create","reason":"周五交报告","params":{"title":"提交报告","due":"2027-01-01T15:00:00+08:00"}}
```

设备在系统授权和用户批准后执行。首次打开请求时可以检查权限，用户也可在「设置 → 权限」中管理授权。发起方用 `GET /api/v1/requests/{id}?wait=25` 获取结果并检查终态，自动化通过回调接收结果。批量请求按原始索引逐项核对。多设备领取、重试与结果保留规则见[设备请求](requests.md)。

## 开发与验证

[服务端目录](../server/internal/model/capabilities.go)定义 28 项操作及参数。[请求收件箱](../apple/OrbiPinApp/Sources/Requests/RequestInbox.swift)登记当前设备能处理的操作，位置请求单独走地图审核。[设备操作](../apple/OrbiPinApp/Sources/NativeOperations.swift)负责日历、提醒事项和 AlarmKit 的校验与执行。

修改时运行 `go test ./server/internal/model/... ./server/internal/api/...` 和 [iOS 测试](../apple/README.md#开发与验证)。在支持的设备上核对未授权、拒绝、撤销权限、目标已变化、断网后补交回执，以及多台设备同时收到同一请求的情况。
