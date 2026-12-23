# 第三方依赖

## 托管服务

[go.mod](../go.mod) 和 [go.sum](../go.sum) 记录 Go 依赖的版本和模块校验和。

| 依赖 | 用途 |
| --- | --- |
| PostgreSQL 17、`github.com/jackc/pgx/v5` | 存储账号、自动化、卡片、任务和投递记录，按工作区实施行级安全策略 |
| `github.com/golang-jwt/jwt/v5` | 验证 Apple 身份令牌，签发撤销授权所需的客户端令牌 |
| `github.com/gorilla/websocket` | 向已授权设备和 Agent 发送变更通知 |
| `github.com/MoeForge/moejs` | 在独立脚本进程内编译和运行 JavaScript |
| gVisor `runsc` | 为每次执行创建一次性沙箱。配置见[沙箱部署说明](../deploy/sandbox/README.md) |
| Cloudflare Tunnel、`cloudflared` | Cloudflare 边缘终止公网 TLS，源站主动建立[隧道](../deploy/README.md#cloudflare-tunnel)连接 |
| Caddy | 在回环地址接收隧道请求，限制请求体大小并反向代理 HTTP 和 WebSocket |
| nftables | 限制 IPv4 和 IPv6 对源站 Web、API 和隧道监控端口的直接访问 |

APNs 客户端使用 Go 标准库处理 HTTP/2、TLS 和签名。云端自动化通过宿主执行受[出站策略](../server/internal/core/egress.go)限制的网络请求。

本地开发工具 `orbipin-local` 还使用 `modernc.org/sqlite`、`github.com/boombuler/barcode` 和 `github.com/mattn/go-isatty`。托管版[发布包](../deploy/build.sh)不包含该命令。

## Apple 客户端

AuthenticationServices 提供 Apple 登录，Security 提供钥匙串存储。SwiftUI、WidgetKit、ActivityKit 和 App Intents 负责界面、小组件、实时活动与按钮操作。

[XcodeGen 配置](../apple/project.yml)定义工程和目标。XcodeGen 仅用于生成工程，构建及测试步骤见 [Apple 客户端说明](../apple/README.md)。

## 本地脚本引擎

[QuickJS-NG v0.18.0](../apple/WidgetEngine/README.md) 编译进 Apple 客户端，只使用解释器，不启用系统模块。来源、校验值和许可声明随源码保留。设备执行脚本与服务端的 moejs 共用[同步调用约定](../server/internal/surfacejs/invoke.js)。
