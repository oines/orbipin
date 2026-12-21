# 本地预览工具分发

Agent 会从自己的运行环境选择一个独立可执行文件。Linux、macOS 和 Windows 各有 amd64 与 arm64 两个版本。执行 JS、模拟 HTTP、检查卡片和生成 PNG 全部在本地完成。服务器只分发程序，不收预览草稿。

从项目根目录运行以下命令。构建机需要 Go 1.26 和 Bash。下载工具的 Agent 无需安装这两项依赖。Apple 应用的签名证书只用于 App 发布。

```sh
./deploy/preview/build.sh bin/preview
go test -tags orbipin_check ./server/cmd/orbipin-check ./server/internal/preview
```

默认情况下 `deploy/build.sh` 将六个平台的工具一并打包，服务端在启动时从同一版本的 `preview/` 目录加载它们。只有明确配置了独立的 `ORBIPIN_PREVIEW_TOOLS` 才需要手动部署。此时把 `bin/preview` 中的六个平台子目录上传到服务器的新版本目录。校验每个文件的 SHA-256，与构建输出比对。目录和文件使用 root 所有，权限分别为 0755 和 0644。只有工具根路径可以是符号链接。将 `/opt/orbipin/preview` 原子切换到新目录，再重启 API。服务启动时把链接解析成固定目录并计算下载摘要。在重启通过健康检查前保留旧版本。默认随 API 发布的工具会一起回滚。

- `GET /api/v1/tools/preview` 返回可用平台和每个文件的名称、大小与 SHA-256。
- `GET /api/v1/tools/preview/{platform}` 返回对应平台的单个文件。两个接口都只接受有效 Agent 令牌。
- `GET /api/v1/health` 的 `skillRevision` 只标识 Skill 模板。Agent 用已有的 Bearer 凭据访问 `GET /api/v1/skill/private` 即可更新安装。响应含私有授权，禁止写进日志或仓库。

本地工具不使用个人签名证书。若宿主策略限制运行，遵守系统策略，可在允许的环境按[源码说明](../../server/cmd/orbipin-check/README.md)构建。对照 Apple 原生展示可另用开发测试用的 SwiftUI 渲染器。
