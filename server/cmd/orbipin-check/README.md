# 离线预览程序

`orbipin-preview` 在 Agent 所在的 Linux、Windows 或 macOS 环境生成 PNG。工具无需登录，不依赖 Xcode 或 Apple 开发者证书。运行环境需要能执行本地程序，Agent 还需要能打开 PNG 才能检查画面。只使用已验证来源的工具和脱敏数据。

从仓库根目录用 Go 1.26 构建并运行。Windows 上将可执行文件名改为 `orbipin-preview.exe`。已有工具时可以跳过构建。

```sh
go build -tags orbipin_check -trimpath -ldflags='-s -w' -o bin/orbipin-preview ./server/cmd/orbipin-check
bin/orbipin-preview --help
echo '{"version":2,"root":{"type":"text","text":"下一班车还有 3 分钟"}}' | bin/orbipin-preview --out draft-01 -
```

先看 `draft-01/images/overview.png`。检查小尺寸标签有没有截断、长文本是否挤掉倒计时、深浅两种外观下是否清晰。调整布局后换一个新目录再运行。跨平台预览用于估算布局，Apple 设备上的字体、SF Symbols、系统着色与最终裁切可能不同。

- `--out NEW_DIR` 创建全新目录，保留校验后的 `surfaces.json` 和 `images/` 里的预览。成功时标准输出仅列出快照和总览图的路径。`images/manifest.json` 列出各尺寸预览图及排版告警。目录已存在、父目录不存在或没有可显示的卡片或通知时会报错。请使用私有工作目录，尤其在 Windows 上要检查父目录的访问权限。
- `--appearance light|dark|both` 选择浅色、深色或两种外观，默认 `both`。
- 省略 `--out` 时仅向标准输出写入 JSON 快照。没有卡片时 `surfaces` 为空数组，生成通知时另有 `notifications` 数组。日志和错误走标准错误流，失败时退出码非零。可以把快照再次用作输入，无需重复执行 JS。
- `--font-license` 输出随工具分发的字体许可。

## 选择输入

- JavaScript 文件导出 `run(ctx)`，独立运行一次。可选的[程序清单](../../../examples/github-release/manifest.json)支持 `name`、`displayName`、`symbol`、`behaviors`、`actions`、`permissions`、`triggers` 和 `sourceFile`。工具校验这些字段，只执行命令行指定的脚本。定时器不会启动。没有清单时默认开放状态和视图，只允许模拟响应中出现的主机。
- JSON 可以是一份 View v2、一份包含 `title` 和 `view` 的发布请求，或 `GET /api/v1/surfaces` 返回的 `{"surfaces":[...]}`。裸视图默认为小组件。预览灵动岛时在发布请求中设置 `"presentations":["live_activity"]`。快照保留已有的 ID 和版本。
- `-` 从标准输入读取，以左大括号开头时按 JSON 处理。

## 复现一次执行

```sh
cat > fixture.json <<'JSON'
{
  "now": "2026-12-17T13:55:00+08:00",
  "event": {
    "type": "manual",
    "payload": {
      "config": {
        "courses": [{
          "id": "m1", "title": "设计基础", "location": "A302",
          "start": "2026-12-17T14:00:00+08:00",
          "end": "2026-12-17T14:45:00+08:00"
        }]
      }
    }
  }
}
JSON
bin/orbipin-preview --manifest examples/campus-schedule/manifest.json \
    --fixture fixture.json --out draft-02 examples/campus-schedule/program.js
bin/orbipin-preview --fixture fixture.json --appearance dark --out draft-03 draft-02/surfaces.json
```

如需模拟按钮和外部接口，可用以下 fixture。所有字段均可省略，默认手动执行。`now` 使用 RFC 3339 时间，同时用于 JS 和预览中的倒计时，省略时取当前时间。动作的参数放入 `event.payload.params`，Webhook 用 `event.type = "webhook"` 与 `payload.body`。模拟请求按 HTTP 方法和完整 URL 匹配，响应体为字符串。未声明的方法默认为 GET，未声明的状态码默认为 200。

```json
{
  "now": "2026-12-20T10:00:00Z",
  "event": {"type":"action","payload":{"actionId":"inc","params":{"step":"2"}}},
  "state": {"n":5},
  "http": [{"method":"GET","url":"https://example.invalid/read","status":200,"body":"{\"count\":7}"}]
}
```

## 预览通知

脚本使用 `orbipin.notify` 时，必须在清单中声明 `"permissions":{"notifications":true}`。每次执行最多一条通知，`key`、`title`、`body` 必填，分别最多 120、60、200 个字符。下面的示例只在本地生成通知预览，没有创建卡片，也不会推送到设备。

```sh
echo '{"permissions":{"notifications":true}}' > notify-manifest.json
echo 'export function run() { orbipin.notify({key:"build-42",title:"构建完成",body:"点按查看结果",onTap:{url:"http://nas.local:8080/jobs/42"}}) }' | bin/orbipin-preview --manifest notify-manifest.json --out draft-04 -
```

检查器会验证可选的点击目标和 APNs 完整载荷大小。通知也可以使用 `onTap: {actionId: "ack", params: {runId: "42"}}`，运行 JS 时要提供声明对应动作触发器的清单。`surfaces.json` 会保留通知、整张小组件或实时活动的点击目标以及 `link` 节点的链接和样式。PNG 只预览外观，检查器不会打开链接或探测目标 App。请使用脱敏的地址进行测试。详见[点击打开网址或 App](../../../protocol/README.md#点击打开网址或-app)。

## 执行边界

预览云端程序时，检查器使用 moejs、托管版宿主调用限额和真实视图校验，脚本上限 64 KiB，执行期限 8 秒，JS 内存上限 32 MiB。HTTP 调用只返回 fixture 数据，未经声明的 URL 会报错。命名授权使用模拟值，不能读取真实凭据。脚本无法访问进程环境、持久数据库或推送服务。

本机版本在进程内运行，未启用生产环境的 gVisor 系统隔离。只用它检查可信来源的代码，使用脱敏样本。不要把令牌或私密链接放进 fixture、脚本或预览输出。检查通过只表示本次输入能运行并发布有效结构，外部接口、真实授权与 Apple 设备显示仍需分别验证。

## 本地交互

从仓库根目录预览[计数器](../../../skills/examples/counter.json)与[连续操作](../../../skills/examples/counter-actions.json)。

```sh
bin/orbipin-preview --fixture skills/examples/counter-actions.json --out draft-05 skills/examples/counter.json
```

输入为含 `key`、`title`、`script` 和可选 `data` 的单个 Surface 创建请求。工具从初始状态生成一份完整的 View 文档。此后每次根据当前布局选中控件，执行同步的 `onAction` 和 `render`，再校验下一份文档。输出中的 `steps` 记录各步状态。查看 `images/manifest.json` 和每步的各尺寸 PNG，确认计数依次为 5、6、7、0。

脚本上限 32 KiB，配置和本机状态分别为 64 KiB。每次计算使用独立的 8 MiB 解释器，限时 1 秒。一次模拟至多 12 次点按，总限时 8 秒。详见[预览说明](../../../skills/references/preview.md)。
