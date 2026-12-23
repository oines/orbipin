# OrbiPin Protocol v1

服务器、Apple 客户端和 Agent Skill 使用同一份协议。HTTP 接口以 `/api/v1` 为前缀，当前服务器报告的版本为 `1.1.0`。JSON 字段使用 camelCase，时间戳使用 RFC 3339 UTC 字符串。托管配置与验证见[服务器命令](../docs/cli.md)。

## 认证与工作区

托管服务基址为 `https://orbipin.oines.dev`。每个 Apple 账号有独立的工作区，同一账号登录的设备共享程序和卡片。受保护接口使用请求头 `Authorization: Bearer <token>`。服务器根据凭据确定工作区、角色和设备身份。

| 身份 | 凭据 | 权限 |
| --- | --- | --- |
| 设备 | 登录响应的 `token`，前缀 `op_dev_` | 获取本机状态、注册推送与实时活动、提交动作、调整展示位置、暂停卡片、删除独立卡片、退出本机 |
| 管理员 | 登录响应的 `managementToken`，前缀 `op_mgr_` | 管理本账号的程序、展示面、事件、设备、Agent、凭据及授权 |
| Agent | 通过 `POST /api/v1/tokens` 创建，前缀 `op_agt_` | 管理同一工作区的程序和展示面、读取事件、发起和查询自己的设备请求。不能修改卡片展示偏好、管理设备、发放 Agent 令牌或批准凭据授权 |

**同一次登录会签发两种凭据。** 读取设备状态、登记推送和提交 `POST /api/v1/actions` 时使用设备令牌。`/api/v1/device/requests` 及其子路径需要主 App 的管理凭据。主应用将管理凭据保存在私有 Keychain 中，小组件和 Intent 只使用设备令牌。详见[账号与设备](#账号与设备)。

无效或已撤销的凭据返回 `401 unauthorized`，有效凭据缺少对应权限返回 `403 forbidden`。API 错误格式如下。

```json
{"error":{"code":"unauthorized","message":"missing or invalid token"}}
```

## 独立小组件与设备请求

所有展示面都使用 [View v2](../skills/references/ui.md)。通过 `POST /api/v1/surfaces` 直接发布独立卡片。静态卡片提供 `view`，离线交互卡片提供 `script` 和可选的 `data`。需要定时更新、Webhook 或云端按钮时，由自动化发布自己的 `view`。

### 本机交互

下例创建一个计数器。点按钮时，`onAction` 更新本机状态，`render` 一次性返回所有尺寸共用的文档。

```json
{
  "key": "daily-count",
  "title": "计数器",
  "data": {"step": 1},
  "script": "function onAction(ctx) { if (ctx.action === 'add') ctx.state.n = (ctx.state.n ?? 0) + ctx.data.step } function render(ctx) { return {version:2, root:{type:'button', label:String(ctx.state.n ?? 0) + ' 次，点按增加', actionId:'add'}} }"
}
```

- `script` 是最多 32 KiB 的 UTF-8 JavaScript。创建时提供非空 `key`，仅支持 `presentations: ["widget"]`。不能同时提交 `view` 或绑定 `programId`。服务端校验初始渲染，响应中的 `view` 是供旧客户端显示的只读快照。
- `ctx.data` 来自 Surface 顶层 `data`，是同账号共享的只读输入，默认 `{}`。`ctx.state` 是每台设备独立保存的交互进度，初始为 `{}`。两者都是最多 64 KiB 的 JSON 对象。`ctx.now` 是本次执行的 Unix 毫秒整数。View 文档内部的 `view.data` 只用于布局绑定。
- `onAction(ctx)` 根据 `ctx.action` 和 `ctx.params` 同步修改 `ctx.state`。按钮、开关和整卡动作都由这个入口处理。本机开关同时传入表示目标状态的 `ctx.params.value` 字符串，值为 `"true"` 或 `"false"`。
- `render(ctx)` 同步读取 `state`、`data` 和 `now`，返回一份包含 `version: 2`、`root` 和可选 `variants` 的文档。首次安装、输入或脚本更新、点击、缓存缺失和倒计时到期时生成新视图。切换尺寸和外观读取已保存的视图。渲染失败不会提交本次状态。
- 本机脚本不能调用系统、访问网络、加载远程图片或使用异步任务。图片使用内置资源。显式链接可在用户点按后交由系统打开。完整示例见[本机脚本](../skills/references/local.md)。

### 请求设备执行操作

Agent 调用 `GET /api/v1/capabilities` 和 `GET /api/v1/capabilities/{group}` 读取[设备操作目录](../docs/system-apis.md)。使用 `POST /api/v1/requests` 创建请求。处于 `pending` 或 `executing` 时继续用同一 ID 查询。可选 `GET /api/v1/requests/{id}?wait=25` 会等待终态或超时，`wait` 为 0 至 25 的整数秒，省略或传 0 即时返回。只有原 Agent 能读取结果或调用 `POST /api/v1/requests/{id}/cancel` 撤回尚未领取的请求。云端自动化通过回调取得结果。设备领取、逐次确认和断网恢复见[设备请求](../docs/requests.md)。

## View 文档

本机交互、静态展示面和云端自动化的输出都使用 `version: 2`。下列原语的数据绑定与条件显示为静态声明。

```json
{
  "version": 2,
  "data": { "title": "正在更新", "progress": 0.35 },
  "root": {
    "type": "vstack",
    "gap": 8,
    "children": [
      { "type": "text", "text": { "$ref": "title" }, "style": "headline" },
      { "type": "progress", "value": { "$ref": "progress" } }
    ]
  },
  "variants": {
    "widgetSmall": { "type": "gauge", "value": { "$ref": "progress" } },
    "islandMinimal": { "type": "symbol", "name": "arrow.clockwise" }
  }
}
```

- `root` 必填，作为未提供对应变体时的通用布局。
- 可选的文档级 `onTap` 与 `root` 同级，整卡可以打开地址或执行动作。`url`、`actionId` 和 `params` 的值支持 `$ref`。
- `variants` 可选；Agent 可为每个展示面（Widget 尺寸、锁屏、灵动岛各区域）独立定义布局。
- `data` 可选：最多 32 个键，键名匹配 `^[a-zA-Z_][a-zA-Z0-9_]{0,31}$`；值只能是字符串（≤512 字符）、有限数字（±1e9）、布尔或数字数组（≤60 项）。
- **数据绑定**：可绑定属性可写成 `{"$ref": "dataKey"}`，服务端校验与客户端渲染前都会替换为 `data` 中对应值。绑定键必须存在，解析后的值必须满足字段类型、枚举、长度与范围约束。`gap`、`align`、`columns`、`minLength`、`frame`、`padding`、`maxLines`、`fit`、`cornerRadius`、`shape.kind` 属于结构字段，不可绑定；`button`/`toggle` 的 `params` 值也支持 `$ref`（解析后必须是字符串）。
- **条件显示**：任意**非根**节点可带 `when`；条件为 false 时该节点在布局前被移除（间距随之收缩）。根节点与变体根节点不允许 `when`。

```json
{"ref": "arrived", "op": "eq", "value": false}
```

```json
{"all": [{"ref": "score", "op": "gte", "value": 60}, {"not": {"ref": "hidden"}}]}
```

- `op`：`truthy`（默认）、`exists`、`eq`、`ne`、`gt`、`gte`、`lt`、`lte`。
- `ref` 指向 `data` 键；键缺失时 `exists`、`truthy` 与所有比较均为 false。
- `truthy`：布尔真、非零数字、非空字符串、非空数组为真。
- `eq`/`ne` 仅比较字符串/数字/布尔且类型必须一致；`gt`/`gte`/`lt`/`lte` 仅用于数字。
- 组合：`{"all": [...]}`、`{"any": [...]}`（1–8 项）、`{"not": {...}}`；嵌套深度 ≤4，单个 `when` 最多 16 个叶条件。
- 校验时，若 `ref` 指向的键存在，操作与 value 类型必须与该 `data` 值匹配。

### 通用属性

所有节点均支持：

| 字段 | 说明 |
| --- | --- |
| `when` | 条件显示（仅非根节点） |
| `frame` | 尺寸约束：`width`/`height` 为 `8..400` 整数点值或 `"fill"`（占满可用空间）；`minWidth`/`maxWidth`/`minHeight`/`maxHeight` 为 `0..400` 整数。数值 `width`/`height` 不能与同轴 `min/max` 同用；`"fill"` 可配合 `min/max`；`max ≥ min`。`image` 与 `shape` 必须同时给出 `width` 与 `height`。 |
| `padding` | 内边距可选 0、4、8、12、16、20、24。先加内边距再应用外框 `frame` |

### 样式与枚举

- `color`：`text`（默认）、`muted`、`brand`、`accent`、`success`、`warning`、`danger`
- `style`（文本/计时/日期字体）：`largeTitle`、`title`、`headline`、`subheadline`、`body`（默认）、`callout`、`footnote`、`caption`、`code`
- `weight`：`regular`、`medium`、`semibold`、`bold`（省略时使用该文本样式的系统默认字重，例如 `headline` 为 semibold）
- `design`：`default`（默认）、`rounded`、`serif`、`monospaced`
- `align`（文本/网格）：`leading`（默认）、`center`、`trailing`
- `hstack.align`：`top`、`center`（默认）、`bottom`
- `vstack.align`：`leading`（默认）、`center`、`trailing`
- `zstack.align`：`topLeading`、`top`、`topTrailing`、`leading`、`center`（默认）、`trailing`、`bottomLeading`、`bottom`、`bottomTrailing`
- `gap`：`0 | 4 | 8 | 12 | 16 | 20 | 24`（布局默认 8；`zstack` 无 `gap`）
- `tone`：`neutral`（默认）、`brand`、`success`、`warning`、`danger`
- `symbol.size`：`small`、`medium`（默认）、`large`
- `button.style`：`primary`、`secondary`（默认）、`plain`
- `gauge.style`：`circular`（默认）、`linear`
- `image.fit`：`fit`（默认）、`fill`；`image.cornerRadius`：`none`（默认）、`small`、`medium`、`large`、`full`
- `shape.kind`：`rectangle`（默认）、`roundedRectangle`、`circle`、`capsule`；`shape.cornerRadius`：`small`、`medium`、`large`（默认 `medium`，仅圆角矩形使用）
- `timer.direction`：`down`（默认）、`up`
- `date.format`：`time`（默认）、`date`、`relative`、`offset`

### 原语

布局：

| type | 字段 | 说明 |
| --- | --- | --- |
| `hstack` | `children`（必填，≤24）；`gap`（默认 8）；`align`（默认 `center`） | 水平栈 |
| `vstack` | `children`（必填，≤24）；`gap`（默认 8）；`align`（默认 `leading`） | 垂直栈 |
| `zstack` | `children`（必填，≤24）；`align`（默认 `center`） | 叠放；可配合 `shape` 作为背景 |
| `grid` | `children`（必填，≤24）；`columns`（1–4，默认 2）；`gap`（默认 8）；`align`（默认 `leading`） | 等宽网格，行优先排列 |
| `spacer` | `minLength`（0–200，默认 0） | 弹性占位；栈内沿主轴扩展，单独/叠放时双向扩展 |
| `divider` | — | 系统分割线 |

内容：

| type | 字段 |
| --- | --- |
| `text` | `text`（必填，1–240 字符）；`style`；`weight`；`design`；`color`；`align`；`maxLines`（1–4） |
| `symbol` | `name`（必填，SF Symbol 名，≤80）；`size`；`weight`；`color` |
| `image` | `source`（必填）与 `frame`（必填，含 `width`/`height`）：`{"kind":"url","url":"https://…"}` 或 `{"kind":"asset","name":"资源名"}`；`fit`；`cornerRadius`；`alt`（无障碍标签，≤80） |
| `shape` | `frame`（必填，含 `width`/`height`）；`kind`；`color`（默认 `muted`）；`opacity`（0.05–1，默认 1）；`cornerRadius` |
| `badge` | `text`（必填，1–40 字符）；`tone`（默认 `neutral`） |

数据：

| type | 字段 |
| --- | --- |
| `timer` | `target`（必填，RFC 3339）；`direction`；`style`；`weight`；`design`；`color`。使用系统原生计时文本（SwiftUI `Text(timerInterval:…)`），不轮询服务器。 |
| `date` | `date`（必填，RFC 3339）；`format`（默认 `time`）；`style`；`weight`；`design`；`color`。使用系统日期样式；`relative`/`offset` 由系统自动刷新。 |
| `progress` | `value`（必填，0–1）；`color`（默认 `brand`） |
| `gauge` | `value`（必填，0–1）；`style`（默认 `circular`）；`color`（默认 `brand`） |
| `sparkline` | `values`（必填，1–60 个数字，每项 ±1e9）；`style`（`line` 默认 \| `bar`）；`color`（默认 `brand`）；建议设置 `frame.height`（缺省按 24pt 高度渲染）；单值时画中线/半高柱。 |

交互：

| type | 字段 |
| --- | --- |
| `button` | `label`（必填，1–40 字符）；点击目标（见下方）。可选 `style` 和 `symbol`。具名动作可带 `params`（≤16 项，字符串值 ≤256）和 `disabled`（默认 false）。瞬时动作，不保持按下状态。 |
| `toggle` | `label`（必填）；`isOn`（必填 bool）；`actionId`（必填）；`params`；`symbol`。仅用于布尔状态；系统乐观切换，以本机写入或云端回传的结果为准。 |
| `link` | 必填 `label`（1 至 40 字符）和点击目标。可选 `symbol` 和 `style`（`primary`、`secondary`、`plain`）。省略样式时沿用原链接外观。 |

### 变体与降级

下表列出原生客户端的实际展示策略。显式变体优先。未提供专用布局时，受限区域会从通用文档提取适合该位置的内容。

| 变体 | 展示面 | 缺失时回退 |
| --- | --- | --- |
| `widgetSmall` / `widgetMedium` / `widgetLarge` / `widgetExtraLarge` | WidgetKit 系统小组件（`systemSmall`…`systemExtraLarge`；iPad 支持 extraLarge，iPhone 不支持） | `root` |
| `lockScreenCircular` / `lockScreenRectangular` / `lockScreenInline` | 锁屏 accessory 小组件（`accessoryCircular` / `Rectangular` / `Inline`） | 从 `root` 提取圆形图标或仪表、矩形简版、单行摘要 |
| `lockScreen` | Live Activity 锁屏 / 横幅（iPhone、iPad、StandBy、非灵动岛设备横幅） | `root` |
| `islandMinimal` | 灵动岛最简形态（多活动并存、StandBy 顶部） | 从 `root` 提取一个图标 |
| `islandCompactLeading` / `islandCompactTrailing` | 灵动岛紧凑态左右区域 | 左侧优先使用 `islandMinimal`，否则取图标。左右和最简变体都缺失时，右侧尝试显示计时、百分比或短文本，否则缺失的右侧留空 |
| `islandExpandedLeading` / `Trailing` / `Center` / `Bottom` | 灵动岛展开态四个独立区域 | 四者都未定义时把 `lockScreen`（否则 `root`）放入 `Bottom`；仅定义部分时其余留空 |
| `menuBar` | 兼容已有文档与离线预览，当前 App 无菜单栏入口 | `root` |

### 按钮和文字链接的点击目标

`button` 和 `link` 都支持以下任一种输入。服务端和预览工具会在分发前转换为兼容的 View v2 节点。每个控件只允许一个目标，不能同时指定 `url` 和 `actionId`，也不能把 `onTap` 与顶层目标混用。

| 点击结果 | 输入示例 | 客户端收到的节点 |
|---|---|---|
| 打开网页 | `{"type":"button","label":"看日志","onTap":{"url":"https://github.com/oines/orbipin/actions"}}` | `link`，默认 `secondary` |
| 打开已安装 App | `{"type":"link","label":"打开播放器","url":"player://track/42"}` | `link`，保留链接样式 |
| 执行动作 | `{"type":"link","label":"重试","onTap":{"actionId":"retry","params":{"runId":"42"}}}` | `button`，默认 `plain` |
| 执行动作 | `{"type":"button","label":"确认","actionId":"confirm"}` | `button`，原样保留 |

两种控件都可以把 `url` 或 `actionId`（1–80，非空白）直接写在节点上，也可以放在 `onTap` 下。参数跟随 `actionId` 放在同一层。仅具名动作支持 `params` 和节点级 `disabled`，开关保持原有的 `actionId` 语义。

整张卡片和通知共用 `onTap`。用 `{ "url": "https://github.com/" }` 打开地址，用 `{ "actionId": "ack", "params": { "runId": "42" } }` 交给该展示面的动作处理器。省略时沿用已有行为。卡片上的独立按钮、开关或链接优先处理自身的点击。锁屏单行小组件、紧凑和最小灵动岛不能直接运行按钮，需打开卡片或展开操作。

### 点击打开网址或 App

`link.url` 控制单个链接，`view.onTap.url` 控制整张小组件或实时活动的默认点击，`orbipin.notify` 的 `onTap.url` 控制普通通知的点击。三个入口均由用户主动点击后交给设备处理。服务端不会请求目标地址，点击不触发程序，也不需要增加 `permissions.http`。需要运行程序时改用动作目标，不能把 URL 当作指令执行。

```json
{
  "version": 2,
  "data": {"job": "http://nas.local:8080/jobs/42"},
  "onTap": {"url": {"$ref": "job"}},
  "root": {
    "type": "vstack",
    "children": [
      {"type": "text", "text": "任务 42 已完成"},
      {"type": "link", "label": "查看详情", "style": "primary", "url": {"$ref": "job"}}
    ]
  }
}
```

- 目标是长度不超过 4096 个 UTF-8 字节的绝对 URL。支持 HTTP、HTTPS、内网地址、显式端口，以及设备能够处理的自定义协议，例如 `weixin://`、`myapp://detail/42`、`mailto:me@example.org` 或 `tel:+123`。系统能否打开取决于设备和目标 App。
- `orbipin://surface/<id>` 为应用内卡片入口，ID 作为单个路径段编码，不带查询参数或片段。空格使用 `%20`。不接受带密码的 URL、控制或格式字符、反斜杠、非法百分号转义以及 `file:`、`data:`、`javascript:`、`vbscript:`、`blob:`、`about:`。避免在目标中放入令牌、凭据或私有链接。
- 小尺寸桌面小组件和矩形锁屏小组件只有一个 URL 点击目标。优先使用整卡目标，未设置时沿用首个链接或回到卡片的行为。支持多个链接的展示面保留独立点击区域。图片加载、脚本请求和第三方凭据沿用原安全限制。

### 展示面能力约束与合理降级

各展示面的渲染约束见 [Apple 展示能力](../docs/apple-capabilities.md)。

| 展示面 | 按钮/开关 | 链接 (`link`) | 远程图片 URL | 约束 |
| --- | --- | --- | --- | --- |
| 系统 Widget 四尺寸 | 支持（iOS 17+，`AppIntent`；锁屏设备需解锁） | `systemSmall` 及以上支持 | 支持（Widget 时间线加载时预取并缓存，失败显示占位） | 仅 WidgetKit 支持的 SwiftUI 视图；无滚动列表/文本输入 |
| `lockScreenCircular` / `lockScreenRectangular` | 支持（iPhone/iPad） | 仅 `Rectangular`；`Circular` 降级为静态文本 | 支持（预取缓存；锁屏 vibrant 单色渲染） | 空间极小；强制单行文本；`Circular` 圆形裁切 |
| `lockScreenInline` | 不支持 → 静态摘要 | 不支持 → 静态摘要 | 不支持 | 单行：提取节点树第一个文本/计时/日期与 SF Symbol，输出系统 `Label`/`Text` |
| `lockScreen`（Live Activity） | 支持（`LiveActivityIntent`，App 进程执行；锁屏设备需解锁） | 支持 | 不联网：显示本地缓存图，否则占位 | 高度超过 160pt 可能被系统截断；无网络；活跃上限 8 小时，结束后锁屏最多保留 4 小时 |
| `islandMinimal` / 紧凑态左右区域 | 不支持 → 静态标签 | 不支持 → 静态文本 | 仅本地缓存图，否则占位 | 受限宽度需适配 28pt 圆形区域；单行截断；整块点击遵循实时活动的默认目标 |
| 灵动岛展开态四区域 | 支持（iOS 17+） | 支持 | 仅本地缓存图，否则占位 | 不可自定义背景色；动画 ≤2s |
| `menuBar` | 仅离线预览 | 静态 | 占位 | 兼容单行布局 |

通用降级规则：

- 不支持交互的展示面：`button` 渲染为静态标签（保留 `disabled` 透明度），`toggle` 渲染为不可点击的静态开关，`link` 渲染为普通文本；节点保留，布局稳定。
- 不支持远程图片的展示面：`image`（`kind: url`）渲染为带尺寸约束的中性圆角占位（SF Symbol `photo` / 等价图标）；`asset` 缺失时同样占位。
- 紧凑/单行展示面（`island*Compact*`、`islandMinimal`、`menuBar`、`lockScreenInline`、`lockScreenCircular`）：未指定 `maxLines` 的 `text` 默认单行截断；`lockScreenInline` 折叠为单行摘要；其余元素由系统或渲染器省略，不报错。
- 未知/缺失变体按上表回退，不因缺少某个展示面布局而拒绝 Surface。
- Live Activity `content-state` 只携带 `root`、`data`、`onTap`、`lockScreen` 与 7 个灵动岛变体；`widget*`、`lockScreenCircular/Rectangular/Inline`、`menuBar` 不进入实时活动载荷，也不计入 4 KB 限制。

约束与校验：

- 单文档序列化后 ≤32 KB；节点总数 ≤256；嵌套深度 ≤12；单容器子节点 ≤24；`params` ≤16 项。
- Surface 含 `live_activity` 时，服务端按 Apple 推送格式计算 `content-state` 与 `attributes` 的序列化体积（含过滤后的 `root`、`data`、`onTap`、锁屏与灵动岛变体）；超过 4096 字节返回 `view_too_large_for_live_activity`（含实际字节数）。
- 未知 `type`/字段、枚举越界、绑定缺失或解析后类型不符、条件类型不符、帧约束非法、`image`/`shape` 缺少 `frame` 等均返回 `invalid_view`。
- 交互只传递 URL 或由 `actionId` 和字符串参数描述的动作。脚本属于 Surface 顶层字段，View v2 文档只表示布局和动作目标。

完整 JSON Schema 见 [view.schema.json](schema/view.schema.json)，示例见 [sample-surface.json](examples/sample-surface.json)。

## 程序、卡片与 Surface

云端自动化按程序管理运行条件、权限和状态。一个程序可生成多张卡片，也可只发送通知。Agent 先用 `GET /api/v1/programs` 找到已有程序。通过卡片定位时，在 `GET /api/v1/surfaces` 的结果里匹配 `cardId`，再按 `programId` 读取并编辑生成它的程序。没有活跃卡片的程序也可继续运行。

卡片按 `cardId` 聚合同一组展示。每个 Surface 有独立的生命周期。一个视图同时提供小组件与实时活动时只需发布一次。若常驻小组件与临时实时活动分别更新和结束，则使用不同的 `key` 和相同的 `cardKey`。

| 字段 | 语义 |
| --- | --- |
| `cardId` | 服务端生成。无分组时等于 Surface ID。同一程序内相同的 `cardKey` 得到同一个 ID，直接发布使用独立的命名空间 |
| `cardKey` | 可选，非空且最多 80 字节。分组后不可改名。保持同一张卡片的标识稳定 |
| `cardTitle`、`cardSymbol` | 标题最多 80 个字符，SF Symbol 名最多 80 字节。两者均可选，同卡的所有视图应保持一致 |
| `locations` | 用户允许展示的位置，可选 `widget`、`live_activity`，兼容已有的 `menu_bar`。空数组仅在 App 内显示。展示还取决于视图支持情况和系统设置 |
| `paused`、`programDisabled` | 有效暂停状态、来源程序是否停用。调整卡片偏好不改变程序启停状态 |
| `cycle` | 用于区分再次启动的实时活动。Surface 的 `version` 跨轮次仍递增 |
| `programName`、`rule`、`permissions` | 来源程序、规则摘要与声明权限。凭据仅含名称，不含值 |

| 方法与路径 | 身份 | 说明 |
| --- | --- | --- |
| `PATCH /api/v1/cards/{cardId}` | 设备、管理员 | `{paused?, locations?}` 至少传一项，位置不重复。返回 `200 {"ok":true}` |
| `DELETE /api/v1/cards/{cardId}` | 设备、管理员 | 永久删除独立卡片，返回 204。程序生成的卡片返回 `409 program_card` |
| `DELETE /api/v1/cards/{cardId}?scope=widget` | 设备、管理员 | 用户明确删除一个小组件，兼容传入旧版 surface ID。独立组件直接删除。自动化的该项输出从所有设备移除，保留自动化及其他输出，后续同标识更新不再展示。成功返回 204 |

卡片偏好在同一账号的设备间共享。暂停卡片会隐藏展示并拒绝按钮请求。程序仍可更新内容和发送通知。要停止运行，停用程序即可。要让程序不再生成某个展示面，结束那个 Surface 并从程序中移除对应发布逻辑。

## Surface

```json
{
  "id": "srf_...",
  "cardId": "srf_...",
  "paused": false,
  "locations": ["widget", "live_activity", "menu_bar"],
  "cycle": 1,
  "programId": "prg_...",
  "key": "next-class",
  "title": "人工智能技术基础",
  "presentations": ["widget", "live_activity"],
  "view": { "version": 2, "root": { "type": "spacer" } },
  "status": "active",
  "version": 1,
  "expiresAt": "",
  "createdAt": "2026-12-17T06:00:00Z",
  "updatedAt": "2026-12-17T06:00:00Z",
  "endedAt": ""
}
```

- `presentations` 取值为 `widget`、`live_activity`。发布时省略或传空数组，默认使用 `widget`。本机脚本只支持 `widget`。
- 程序内用相同 `key` 再次调用 `orbipin.surface.publish` 会更新已有 Surface。独立卡片的 `programId` 为空，`key` 使用独立命名空间。纯视图可按键重新发布。若新旧任一方带脚本，重复创建同一 `key` 返回 `409 duplicate_key`，请按 ID 更新。
- `status`：`active` | `ended`。`expiresAt` 到期后由服务端结束并广播。
- 更新 / 结束均递增 `version`。实时活动每次状态或视图变化通过本地更新或 APNs 投递。

### 实时活动状态映射

Apple 端 `OrbiPinActivityAttributes`：

```json
{ "surfaceId": "srf_..." }
```

`OrbiPinActivityAttributes.ContentState`（APNs `content-state` 必须与此结构一致）：

```json
{
  "surfaceId": "srf_...",
  "version": 3,
  "title": "人工智能技术基础",
  "view": { "version": 2, "root": { "type": "text", "text": "人工智能技术基础" } },
  "updatedAt": "2026-12-17T06:10:00Z"
}
```

当 Surface 同时包含 `widget` 与 `live_activity` 时，Live Activity 的 `view` 只携带 `root`、`data`、`onTap` 以及 `lockScreen`、`islandMinimal`、`islandCompactLeading`、`islandCompactTrailing`、`islandExpandedLeading`、`islandExpandedTrailing`、`islandExpandedCenter`、`islandExpandedBottom` 变体；`widget*`、`lockScreenCircular/Rectangular/Inline`、`menuBar` 不会进入 `content-state`，也不计入 4 KB 限制。

客户端本地创建 Live Activity 时同样编码上述过滤后的原始视图 JSON（保留 `data` 与 `$ref`，不展开绑定值），因此客户端实际编码体积与服务端的 4 KB 校验口径一致。

## API

### 公共与 Skill 分发

| 方法与路径 | 说明 |
| --- | --- |
| `GET /api/v1/health` | 无需认证，返回 `{"ok":true,"time":"...","skillRevision":"..."}` |
| `GET /skill.md` 或 `GET /SKILL.md` | 无需认证，返回供 Agent 阅读的 SKILL.md；服务端会把模板中的 `{{ORBIPIN_URL}}`、`{{ORBIPIN_API}}` 替换为托管服务配置的公开地址 |
| `GET /api/v1/skill` | 无需认证，返回 `{"url": "<base>/skill.md", "markdown": "..."}`，便于 Agent 以 JSON 发现 Skill |
| `GET /s/{key}/SKILL.md` | 私有 Skill，校验未被吊销的 Agent 凭据，返回当前服务器地址和该凭据。无效时返回 404。响应禁止缓存 |
| `GET /api/v1/skill/private` | 已接入的 Agent 用现有令牌刷新私有 Skill。可根据 `health` 的 `skillRevision` 判断是否需要更新 |

公开 Skill 只提供 API 用法。在 App 中点「＋ → 接入 Agent」，输入名称并复制指令。App 仅在创建时展示私有链接，但持有者在吊销前可反复读取并使用其中的 Agent 凭据。请勿把私有路径写入日志。

### Programs

管理员与 Agent 可管理程序。凭据授权接口仅限管理员。

| 方法与路径 | 说明 |
| --- | --- |
| `GET /api/v1/programs` | 程序摘要列表 `{programs: ProgramSummary[]}` |
| `POST /api/v1/programs` | 创建程序，包含源码、说明、触发器和权限，返回 `201 ProgramDetail` |
| `GET /api/v1/programs/{id}` | `ProgramDetail`，包含摘要和当前 `source` |
| `PUT /api/v1/programs/{id}` | 提交变动字段。等价触发器保留 ID、Webhook 和计划时间 |
| `PATCH /api/v1/programs/{id}` | 更新 `enabled` 或 `name`，至少一个字段，返回 `ProgramDetail` |
| `GET /api/v1/programs/{id}/grants` | 管理员读取当前授权 `{version,secrets}` |
| `PUT /api/v1/programs/{id}/grants` | 管理员用上次读取的 `version` 替换授权 `{version,secrets}`。仅接受已保存且程序已声明的名称，空数组撤销全部。授权依据已变更时返回 `409 version_changed` |
| `DELETE /api/v1/programs/{id}` | 永久删除程序及关联卡片，取消未执行任务，返回 204 |
| `POST /api/v1/programs/{id}/run` | 手动触发，body `{payload?: object}`，返回 `202 {jobId}` |
| `POST /api/v1/examples/{id}` | 兼容已有客户端的云端示例。新版 App 在设备上试玩，通过 `POST /api/v1/surfaces` 安装本机脚本。此接口供管理员安装 `focus`、`counter` 或 `checklist`。请求体仅含 `language`，取 `en` 或 `zh`，返回 `202 {programId,jobId}`。已有活跃示例时返回 `200 {programId}` |

`PUT` 和 `PATCH` 可将上次读取到的 `updatedAt` 作为 `expectedUpdatedAt` 提交。服务器在同一事务中检查时间并保存修改。时间不匹配时返回 `409 version_changed`。客户端应重新读取程序后合并。

程序摘要和详情可包含四个顶层说明字段，创建程序或 `PUT` 时可选填。说明由作者提供。权限、触发器和运行结果以实际配置和事件为准。

| 字段 | 内容 |
| --- | --- |
| `displayName` | 用户看到的名称，最多 60 字符 |
| `symbol` | SF Symbol 名称，首字符为英文字母或数字，后续可含点、下划线和连字符，最多 80 字符 |
| `behaviors` | 描述触发条件和结果的字符串数组，最多 10 条，每条 160 字符 |
| `actions` | 以 `actionId` 为键的对象，最多 24 项。键最长 80 字节，操作说明最长 120 字符 |

说明均为单行。用 `""`、`[]` 或 `{}` 清空对应字段。改动源码时请同时提交最新 `behaviors` 和 `actions`，省略的这两项会清空。仅改说明会保留凭据授权。源码或权限变更后需重新授权。

下面的示例创建一个计数程序。创建后，调用一次 `POST /api/v1/programs/{id}/run` 发布卡片。此后每次点击「加一」，服务器会按 `actionId` 运行同一个程序。

```json
{
  "name": "tap-counter",
  "displayName": "计数器",
  "symbol": "number",
  "behaviors": ["在设备间同步计数。"],
  "actions": {"increment":"计数加一"},
  "source": "export function run(ctx) { const n = (orbipin.state.get('n') || 0) + (ctx.trigger.kind === 'action' ? 1 : 0); orbipin.state.set('n', n); orbipin.surface.publish({key:'counter', title:'计数', view:{version:2,root:{type:'vstack',children:[{type:'text',text:String(n)},{type:'button',label:'加一',actionId:'increment'}]}}}); }",
  "permissions": {"http": [], "state": true, "surfaces": true, "secrets": []},
  "triggers": [{"kind": "action", "config": {"actionId": "increment"}}],
  "enabled": true
}
```

- `name` 唯一，匹配 `[a-z0-9][a-z0-9-]{1,63}`。
- `permissions.http` 为主机白名单（允许子域匹配规则：精确主机或 `.example.com` 后缀）；`state` 默认 `true`，`surfaces` 默认 `true`，`notifications` 默认 `false`。`secrets` 列出申请使用的凭据名。
- Trigger `kind`：`interval`（`everySeconds` 为 300 到 2592000 之间的整数）、`cron`（标准 5 段）、`webhook`（生成 `webhookUrl`）、`action`（`actionId`）。
- 每个账号最多 10 个程序、5 个定时触发器（`interval` 和 `cron` 合计）和 32 个等待或运行中的任务。每个程序最多 8 个触发器。队列满时，新任务可能返回 `429 queue_full`。
- 程序运行上下文 `ctx`：

```json
{
  "trigger": {"kind": "interval", "id": "trg_...", "config": {"everySeconds": 300}},
  "event": {"id": "job_...", "type": "trigger", "payload": {"scheduledAtMs":1797487800000}},
  "jobId": "job_...",
  "now": "2026-12-17T06:10:00Z"
}
```

Program 脚本是 ES Module，必须导出 `export function run(ctx)`（同步执行，宿主提供同步 `orbipin` API）：

```js
orbipin.fetch(url, { method?, headers?, body?, credential? })   // -> {status, headers, body}
orbipin.state.get(key)                              // -> any | null
orbipin.state.set(key, value)                       // -> true
orbipin.state.delete(key)                           // -> true
orbipin.state.list(prefix?)                         // -> { [key]: value }
orbipin.surface.publish({ key?, cardKey?, cardTitle?, cardSymbol?, title, presentations?, view, expiresAt? }) // -> Surface
orbipin.surface.update(id, { title?, presentations?, view?, expiresAt? })  // -> Surface
orbipin.surface.end(id, { view? })                  // -> Surface
orbipin.surface.get(id)                             // -> Surface | null
orbipin.surface.list()                              // -> Surface[]
orbipin.notify({ key, title, body, onTap?: { url } | { actionId, params? } })
orbipin.log(message, data?)                         // -> true
```

### 发送通知

声明 `permissions.notifications: true` 后，程序可在条件满足时调用一次 `orbipin.notify`。成功运行后才会进入投递队列。无需发布卡片。`key`、`title`、`body` 均为非空单行文本，分别最多 120、60、200 字符。同一程序的相同 `key` 在 24 小时内去重，每个账号在任意连续一小时内最多 10 条。检查 `delivery` 事件中 `data.kind` 为 `notification` 的推送记录。

需要用户点按通知后查看详情时，可以传入只包含 `url` 的可选 `onTap` 对象。省略时保持原有行为。普通通知会将 URL 作为 `orbipin.onTap.url` 放在 APNs 载荷中，与 `aps` 同级的 `orbipin` 下。完整编码后的载荷不能超过 4096 字节。

```js
orbipin.notify({
  key: "build-42",
  title: "构建失败",
  body: "点按查看日志",
  onTap: {url: "https://github.com/oines/orbipin/actions/runs/42"}
})
```

若用户希望点按通知时执行程序，程序必须声明一个匹配的已启用 `action` 触发器，通知文案应写明点击效果。通知不需要绑定卡片。

```js
orbipin.notify({
  key: "ack-42", title: "构建失败", body: "点按确认已知晓",
  onTap: {actionId: "ack", params: {runId: "42"}}
})
```

这类通知在 APNs 中只携带 `orbipin.onTap.notificationId` 作为动作引用。只有用户点按通知正文时，客户端才用设备凭据提交引用。服务端检查工作区、接收设备、原通知的送达请求、程序版本和触发器。同一次通知在多设备上只执行一次，自创建起 24 小时有效。程序收到 `ctx.event.type === "action"`，载荷中有 `notificationId`、`actionId`、`params`、`deviceId` 和 `requestId`，没有 `surfaceId`。动作处理分支应避免再次发送同一通知。

### 通过宿主使用第三方凭据

程序声明 `permissions.http: ["api.github.com"]` 和 `permissions.secrets: ["GITHUB_TOKEN"]`。用户在 App 中保存凭据并批准该程序使用凭据后，脚本用名称引用它。

```js
const response = orbipin.fetch("https://api.github.com/user", {
  credential: { name: "GITHUB_TOKEN", type: "bearer" }
});
```

- 宿主为 `bearer`（默认）设置 `Authorization: Bearer …`，为 `apiKey` 设置 `X-API-Key`。脚本不能同时指定同名请求头。
- 引用凭据时，`permissions.http` 必须只包含一个精确主机名，目标必须是该主机的 HTTPS 443 端口。带凭据的请求不会跟随重定向。
- 未保存凭据或未授权该程序时，请求默认失败。仅当目标也支持匿名访问时，才将 `credential.optional` 设为 `true`，允许不带凭据请求。
- 脚本可处理外部服务的响应，不能读取保存的密钥原文。授权前应核对请求域名和程序用途。

### Surfaces

管理员与 Agent 可读写展示面。管理员专用的动作接口见表格末行。

| 方法与路径 | 说明 |
| --- | --- |
| `GET /api/v1/surfaces?status=active&limit=200` | `{surfaces: Surface[]}`，按更新时间倒序。省略状态时包含已结束项，`limit` 范围 1–500，默认 200 |
| `POST /api/v1/surfaces` | 发布 `{key?, cardKey?, cardTitle?, cardSymbol?, title, presentations?, view, expiresAt?}` 或本机脚本 `{key, title, script, data?, cardSymbol?}`，返回 `201 Surface` |
| `GET /api/v1/surfaces/{id}` | Surface |
| `PUT /api/v1/surfaces/{id}` | 按需更新标题、卡片元数据、展示位置、过期时间、`view` 或 `script` 与 `data`。可带 `expectedVersion`，过期返回 `409 surface_changed` |
| `POST /api/v1/surfaces/{id}/end` | 结束指定展示面。无脚本时可带最终 `view` |
| `POST /api/v1/surfaces/{id}/actions` | 管理员提交 `{actionId,params?,requestId?}`，返回 `202 {eventId,jobId?,triggered}`。动作不绑定设备身份 |

编辑本机脚本时，提交完整的新 `script` 或新的 `data` 对象。省略其中一项就保留其原值。不要回传只读的 `view`。要将本机脚本换成静态展示，可用 `PUT` 显式提交空字符串 `script` 和替代的 `view`。固定的 `key` 不能修改。

本机脚本的动作由设备执行，提交到云端会返回 `409 local_action`。其他展示面的按钮和开关使用 `POST /api/v1/actions`。两条动作路径都以原始 `surfaceId` 定位展示面。不存在时返回 `404 surface_not_found`，暂停、已结束或已过期返回 `409 surface_not_active`。

`202` 表示已接收。服务器记录 `action.received` 事件，按来源程序和 `actionId` 查找触发器。匹配时，程序从 `ctx.event.payload` 读取 `surfaceId`、`actionId`、`params`、`deviceId`、`requestId`，并可发布新视图。无匹配时 `triggered=false`。Skill 本身不会唤起外部聊天 Agent。

### Events 与 WebSocket

| 方法与路径 | 说明 |
| --- | --- |
| `GET /api/v1/events?limit=100&before=<id>&type=&programId=&surfaceId=` | `{events: Event[]}`，仅管理员与 Agent，按时间倒序。`limit` 范围 1–500，默认 100 |
| `GET /api/v1/ws` | WebSocket 升级使用 Bearer 请求头。托管服务不接受查询参数中的令牌 |

Event：

```json
{
  "id": "evt_...",
  "type": "program.run",
  "level": "info",
  "programId": "prg_...",
  "surfaceId": null,
  "deviceId": null,
  "message": "completed",
  "data": {},
  "createdAt": "2026-12-17T06:10:00Z"
}
```

事件类型：`surface.published`、`surface.updated`、`surface.ended`、`surface.expired`、`action.received`、`program.run`、`program.failed`、`job.skipped`、`program.log`、`delivery`、`device.signed_in`、`device.token_updated`、`live_activity.started`、`live_activity.ended`。

建立连接后先收到 `{"type":"hello","serverTime":"..."}`。后续消息按连接使用的凭据过滤。

| `type` | 数据字段 | 接收者 |
| --- | --- | --- |
| `surface.updated`、`surface.ended` | `surface` | 设备、Agent、管理员 |
| `cards.changed` | 无 | 设备、Agent、管理员 |
| `device.updated` | `device` | 对应设备和管理员 |
| `program.updated`、`program.deleted` | 分别为 `program`、`programId` | Agent、管理员 |
| `event` | `event` | Agent、管理员 |

设备在重连和收到 `cards.changed` 时拉取 `GET /api/v1/device/state`。卡片偏好可以在 Surface 版本不变时更新。客户端按展示面版本合并快照和增量，保留请求期间收到的较新消息。吊销设备或 Agent 会关闭对应连接。仅连接中断不能判定设备失效，应使用本机状态接口重新校验。

### 账号与设备

1. 向 `POST /api/v1/auth/apple/challenge` 发送空请求，读取 `200 {"nonce":"…"}`。将返回的字符串原样设为 Apple 授权请求的 `nonce`。它只能使用一次，5 分钟后过期。
2. 将 Apple 返回的 `identityToken` 和 `authorizationCode` 转为 UTF-8 字符串，与 `nonce` 和设备信息一起发送至 `POST /api/v1/auth/apple`。前两步无需 Bearer。
3. 登录成功后，服务器返回 `200 {device, token, managementToken}`。首次登录自动创建工作区。在其他设备上重复同一流程即可新增设备。

```json
{
  "identityToken": "<Apple identity token>",
  "authorizationCode": "<Apple authorization code>",
  "nonce": "<challenge nonce>",
  "device": {
    "name": "iPhone",
    "platform": "ios",
    "capabilities": {"widgets": true, "liveActivities": true}
  }
}
```

`device.platform` 支持 `ios`、`ipados`、`macos`。Apple 芯片 Mac 运行的 iOS/iPadOS App 使用 `macos` 登记设备。设备名称最多 64 个字符，`model`、`osVersion` 和 `capabilities` 可省略。

| 方法与路径 | 身份 | 说明 |
| --- | --- | --- |
| `DELETE /api/v1/account` | 管理员 | 先获取新 nonce 并再次通过 Apple 验证。请求体为 `{identityToken, authorizationCode, nonce}`。确认同一账号后删除工作区及全部会话，返回 204 |
| `GET /api/v1/devices` | 管理员 | `{devices: Device[]}`，包含已撤销设备 |
| `PATCH /api/v1/devices/{id}` | 管理员 | `{name}`，返回更新后的 `Device`。登录设备的管理角色固定 |
| `DELETE /api/v1/devices/{id}` | 管理员 | 撤销指定设备的凭据并清理推送与实时活动登记，返回 204 |
| `DELETE /api/v1/device/self` | 设备 | 退出本机并撤销两种凭据，返回 204 |
| `GET /api/v1/device/state` | 设备 | `{workspaceId, device, surfaces, serverTime}`，排除已结束和过期项，保留暂停项 |
| `POST /api/v1/device/push-tokens` | 设备 | `{kind: "app"\|"widget"\|"live_activity_start", token}`，返回 204 |
| `POST /api/v1/device/live-activities` | 设备 | `{surfaceId, activityId, pushToken}`，返回 204 |
| `DELETE /api/v1/device/live-activities/{activityId}` | 设备 | 移除本机活动登记，返回 204 |
| `POST /api/v1/device/notification-actions` | 设备 | `{notificationId}` → `204`，只接受服务器保存的通知动作引用 |
| `POST /api/v1/actions` | 设备 | `{surfaceId, actionId, params?, requestId?}` → `202 {eventId, jobId?, triggered}` |

最后一台设备也可以退出，账号、程序和 Agent 授权会保留。离线仅清除本机数据时，服务器授权仍有效，可从另一台设备移除旧记录。

| 错误 | 处理方式 |
| --- | --- |
| `401 invalid_identity` | 获取新的 nonce，重新通过 Apple 验证 |
| `403 account_mismatch` | 删除账号时需使用当前会话对应的 Apple 账号 |
| `409 self_management` | 退出本机时，以设备身份调用 `DELETE /api/v1/device/self` |
| `429 rate_limited` | 稍后重试。工作区写请求每分钟最多 120 次 |
| `503 temporarily_unavailable` | 身份验证服务暂不可用，稍后重新登录 |

Device 示例：

```json
{
  "id": "dev_...",
  "isAdmin": true,
  "canManage": true,
  "name": "iPhone",
  "platform": "ios",
  "model": "iPhone 17 Pro",
  "osVersion": "26.0",
  "capabilities": {"widgets": true, "liveActivities": true, "dynamicIsland": true},
  "online": true,
  "lastSeenAt": "2026-12-17T06:10:00Z",
  "createdAt": "2026-12-17T05:00:00Z",
  "revokedAt": null,
  "push": {"app": false, "widget": true, "liveActivityStart": true, "updatedAt": "2026-12-17T06:10:00Z"}
}
```

### Webhook

向 `POST /api/v1/hooks/{key}` 提交不超过 64 KiB 的 JSON。路径中的随机密钥即授权凭据，无需另加 Bearer。匹配已启用的 `webhook` 触发器后，任务入队并返回 `202 {"accepted": true}`。未知密钥返回 404。

### Settings、Token 与凭据（admin）

| 方法与路径 | 说明 |
| --- | --- |
| `GET /api/v1/settings` | `{workspaceId, version, serverTime, publicUrl, apns:{configured, environment, topic}, limits:{...}}` |
| `GET /api/v1/tokens` | `{tokens: TokenMeta[]}`，只列出 Agent 凭据，含 `lastUsedAt` 和 `revokedAt`，不含明文 |
| `POST /api/v1/tokens` | `{name}`，名称 1–64 个字符。创建 Agent 凭据，返回 201 和一次性展示的明文 `{id, name, kind, token, createdAt, prompt}` |
| `DELETE /api/v1/tokens/{id}` | 仅可吊销有效 Agent 令牌，返回 204，对应私有 Skill 链接同时失效 |
| `GET /api/v1/secrets` | 凭据名称列表 `{secrets: [{name, updatedAt}]}`（不返回值） |
| `PUT /api/v1/secrets/{name}` | `{value}` 写入或覆盖，名称匹配 `^[A-Za-z0-9_]{1,64}$`，值最多 8192 字节。返回 204 |
| `DELETE /api/v1/secrets/{name}` | 删除凭据与关联授权，返回 204 |

## 云端自动化的执行与权限

- 手动运行使用请求体的 `payload`。定时配置位于 `ctx.trigger.config`，定时输入仅含 `scheduledAtMs`。Webhook 输入包含 `body` 和 `contentType`。
- 同一程序的任务串行执行，每次开始时读取当前程序。脚本成功后，状态、Surface、任务完成和待投递记录在短事务内一起提交。失败时不提交暂存修改，保留诊断日志。
- 发生可能已生效的外部写入后，不再自动重试整次运行。应核对上游结果。推送失败独立重试，每条队列记录最多尝试三次，后续版本会替换尚未投递的旧版本。
- 请勿将密钥写入程序源码、状态、视图或日志。管理员和 Agent 均能读取源码与事件。凭据需按程序明确授权，源码或权限变更后需重新审核。删除凭据会一并移除对应授权。
- 每次执行使用独立的 gVisor 沙箱和 moejs 引擎。脚本源码上限为 64 KiB，JS 内存上限 32 MiB，执行预算 8 秒，包含等待空闲实例的时间。
- 脚本通过宿主的 `fetch` 访问已声明且符合出站策略的公网主机。单次执行最多发起 4 次网络请求，响应体上限为 1 MiB。[沙箱说明](../deploy/sandbox/README.md)列出其他调用和消息限制。
- 脚本不能自行授予权限或访问其他程序的状态。
- 调度任务带唯一幂等键：`trigger:<triggerId>:<scheduledAtMs>` 或 `action:<triggerId>:<requestId>`；重启后租约过期可恢复，同一任务不会重复入队。
- 错过的时间槽只补一次最新槽位，不批量补跑；过期任务标记 `skipped`。
- APNs 未配置时投递记录标记 `skipped`（dry-run），不伪造成功。
