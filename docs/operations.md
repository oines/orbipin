# 单机值班手册

## 一分钟排查

在主机上检查下列项目。外部用户只能访问存活检查，执行就绪检查必须直连本机。

```sh
curl -fsS https://orbipin.oines.dev/api/v1/health
curl -sS -i http://127.0.0.1:8787/readyz
systemctl status orbipin orbipin-sandbox caddy postgresql@17-main
journalctl -u orbipin-monitor.service -p err --since '24 hours ago'
journalctl -u orbipin -u orbipin-sandbox --since '10 minutes ago'
```

`/api/v1/health` 仅确认 API 有响应。`/readyz` 正常返回 200。异常时返回 503 和检查项名称，例如 `{"ok":false,"failed":["scheduler","queue"]}`。检查不会执行用户脚本或读取凭据。正常结果不能证明真机登录、Apple 推送和实际展示成功。

| 异常项 | 判断与下一步 |
| --- | --- |
| `https` | 公网检查失败、返回了错误内容或缺少 `no-store`。先比较本机的 `/api/v1/health`，再检查 Caddy、证书和 Cloudflare。 |
| `readiness` | 本地请求失败或响应异常。检查 API 单元、端口与重启记录。 |
| `database` | 只读队列查询失败或超过 2 秒。用 `pg_isready` 检查数据库，再看连接与磁盘压力。 |
| `scheduler` | 调度器超过 30 秒没有成功完成到期扫描。先排查数据库、长任务和进程日志。 |
| `queue` | 到期任务、已过期的执行租约或启用中的定时触发器延误至少 2 分钟，或者已到期推送达到 100 条。先检查执行和投递耗时，避免手动重放外部写操作。 |
| `sandbox` | 8 秒内未等到可用的预热实例。检查沙箱服务状态和 [隔离进程验收](../deploy/sandbox/README.md)，不要绕过沙箱执行。 |
| `disk` | 根目录或 PostgreSQL 所在分区可用空间低于 10% 或 1 GiB，或无法获取容量。用 `df -h` 与 `journalctl --disk-usage` 排查。不要直接删除数据库文件。 |
| `memory` | Linux 的 `MemAvailable` 低于 64 MiB 或读数缺失。用 `free -h`、`systemd-cgtop` 和内核日志检查内存压力。 |
| `backup` / `backup_sync` | 每日加密快照或异地备份同步单元处于 `failed` 状态。用 `journalctl -u orbipin-backup.service -u orbipin-backup-sync.service` 检查磁盘空间、对象存储连通性与凭据。 |
| systemd 单元名 | 对应服务未运行或无法查询。用 `systemctl status` 查看启动失败原因。 |

## 安装与通知

部署支持就绪检查的 API 后，在仓库根目录以管理员身份运行。重复安装会更新单元和脚本，保留监控状态。

```sh
sh deploy/monitor/install.sh
systemctl list-timers orbipin-monitor.timer
cat /var/lib/orbipin-monitor/status.json
journalctl -u orbipin-monitor.service --since '10 minutes ago'
```

监控脚本每分钟检查一次。状态按异常项独立累计。连续 3 次失败报告故障，持续故障每 6 小时提醒一次，连续 2 次正常后报告恢复。状态文件为空对象表示当前没有异常。检查程序正常结束时服务单元可能显示 inactive，这是一次性任务的正常行为。每日产品与任务汇总由[统计定时器](metrics.md#每日汇总)独立执行。需要停用本机监控时运行 `systemctl disable --now orbipin-monitor.timer`。

默认仅写入 journald。要额外推送通知，可在主机上将支持 JSON POST 的 HTTPS 地址写入 `/etc/orbipin-monitor/webhook`，归 root 所有，权限 0600。下一次检查由 systemd 将文件传给监控进程。删除文件即可停用。不要在命令参数、仓库或日志里留下链接。通知仅包含服务名、告警和恢复项，例如 `{"service":"orbipin","alert":["queue"],"recovered":[]}`。不转发响应正文或用户信息，不跟随重定向。发送失败写入本机日志。

同机监控无法在整机断电或主机网络中断时可靠地向外报警。若需覆盖该风险，可以用另一台设备独立访问公开健康接口。私密 Skill、Webhook、授权头和就绪探针都不应交给外部监控服务。
