# 单机部署

托管版使用一台 Debian 13 x86-64 主机。用户直接访问 `https://orbipin.oines.dev`，无需 VPN。Cloudflare 终止公网 TLS，源站上的 `cloudflared` 主动建立隧道，经本机 Caddy（`127.0.0.1:18080`）将 HTTP 和 WebSocket 请求转给 API（`127.0.0.1:8787`）。PostgreSQL 仅限本机访问。管理和发布仍走 SSH。

API 以 `orbipin` 运行，JS 执行进程使用独立的 `orbipin-sandbox` 身份。域名、Apple 应用标识和 App Group 在客户端、服务端与开发者后台必须一致。

## 静态首页

同一域名下，Caddy 从 `/srv/orbipin/site/current` 读取中英文首页、`/landing/` 资源、robots.txt 和 sitemap.xml。按[站点发布说明](../site/README.md)单独安装静态文件。API、私密 Skill、帮助和隐私页仍由原服务提供。

## 日常发布

合并到 `main` 后，[CI](../.github/workflows/ci.yml) 按文件选择发布任务。服务端、嵌入的 Skill、Go 依赖、服务构建或部署流程有变化时，密钥扫描和服务端测试通过后，GitHub 自动调用 [Deploy hosted API](../.github/workflows/deploy.yml) 构建并部署同一提交。单改 Apple 客户端、测试或文档不会重启 VPS。也可以在 `main` 手动触发重新部署。

发布账号的 SSH 公钥绑定固定命令，无法打开交互式终端。接收端按固定路径和大小上限读取 11 个文件（API、沙盒、执行器、沙盒配置、统计命令与六个平台预览程序），校验完整性，切换版本后依次重启沙箱和 API。启动检查失败时尝试恢复上一份可运行版本。公网检查失败时先区分 CDN、源站与应用问题，避免误回退。

```sh
python3 deploy/smoke.py
systemctl status orbipin orbipin-sandbox caddy orbipin-tunnel postgresql
journalctl -u orbipin -u orbipin-sandbox --since '10 minutes ago'
```

发布协议 OPR2 的首次升级需要管理员安装新版 `deploy/release.py` 到 `/usr/local/sbin/orbipin-release`，并将新版 `deploy/stats/daily.py` 安装到 `/usr/local/lib/orbipin/daily.py`。旧格式不混用。此后，预览程序与统计命令随服务升级和回滚，不再单独上传。发布密钥不能更新 root 身份运行的脚本或 systemd 配置。显式配置 `ORBIPIN_PREVIEW_TOOLS` 会覆盖随包的工具目录。

进程就绪检查覆盖数据库、调度器和沙箱，允许原有队列积压。发布后还应确认设备收到卡片、Webhook 更新、按钮响应、Agent 吊销和实时活动生命周期。登录、App Store 和 TestFlight 的凭据清单见 [Apple 发布](../apple/README.md)。

## 数据库升级

API 启动时在接受请求前通过 [Goose](https://pressly.github.io/goose/concepts/transactions/) 执行 PostgreSQL 迁移。SQL 随服务编译，GitHub 无需连接数据库。数据库锁保证同一时刻只有一个实例升级。每个文件单独提交，失败时该文件的变更和记录一起回滚。前面已提交的迁移保留，下次启动继续执行。

- 在 [migrations](../server/internal/store/migrations/) 追加下一个编号的 SQL 文件，以 `-- +goose Up` 开始。已发布文件保持不变。用 `SELECT version_id, tstamp FROM orbipin_schema_history WHERE is_applied ORDER BY version_id;` 核对已执行的编号。
- 第 1 步只执行一次，接管旧库或初始化空库。旧表 `orbipin_migrations` 的最高版本留在 2，兼容上一版服务。第 2 步为缺少程序说明的旧库补列，不覆盖已有说明。
- 新结构须兼容上一版读写。先添加表或可选字段，切换业务读写并分批回填，确认旧服务不再需要后再单独清理。新租户数据表沿用复合外键和强制行级安全策略。不要在启动事务中做长时间回填。
- 启动失败会触发服务回退。不会自动执行数据库降级。如迁移失败，先查看 `journalctl -u orbipin`，修复原因后重新部署。

## 域名与首次安装

新主机无需开放 Web 入站端口。不要为身份、API、Webhook 或 Skill 路径添加强制缓存。私密 Skill 链接和 Webhook 路径本身就是凭证，请勿记录原始请求 URL。使用其他域名时同步修改 [隧道入口](tunnel/config.yml)、[Caddyfile](Caddyfile)、`ORBIPIN_PUBLIC_URL`、Apple 客户端和验收脚本。

先在开发机执行 `make release` 和 `ssh-keygen -t ed25519 -f <仓库外的专用部署密钥路径>`。在主机安装 PostgreSQL 17、Caddy、sudo、Python 3、curl 和 [gVisor 官方稳定版 runsc](https://gvisor.dev/docs/user_guide/install/)。将仓库里的 `deploy/`、`bin/release/` 和**部署公钥**复制到主机的受控目录。以下初始化命令仅用于新主机，使用 root 在该目录运行。

```sh
# 如 runsc 已安装在 /usr/bin，提供沙箱配置约定的路径。
test -x /usr/local/bin/runsc || ln -s /usr/bin/runsc /usr/local/bin/runsc
bash deploy/bootstrap.sh
cp -R bin/release /opt/orbipin/releases/initial
chown -R root:root /opt/orbipin/releases/initial
ln -s /opt/orbipin/releases/initial /opt/orbipin/current
bash deploy/sandbox/install.sh
bash deploy/install-release.sh "$PWD/deploy.pub"
systemctl start orbipin
python3 deploy/sandbox/check.py
```

初始化脚本只在主密钥不存在时生成 32 个随机字节。生产环境请另行妥善保管 `/etc/orbipin/vault.key`。数据库和密钥缺一都会影响恢复。服务端的普通二进制更新由工作流完成。涉及 systemd 单元、Caddy、发布接收脚本和运维密钥的更改需要管理员单独安装。

### Cloudflare Tunnel

在源站按 [Cloudflare 官方 APT 说明](https://pkg.cloudflare.com/) 添加 `cloudflared` 签名软件源，执行 `apt-get update && apt-get install cloudflared nftables`。若限制出站，允许隧道连接 Cloudflare 的 TCP/UDP 7844 端口。

在可信管理机上[创建本地管理的隧道](https://developers.cloudflare.com/cloudflare-one/networks/connectors/cloudflare-tunnel/do-more-with-tunnels/local-management/create-local-tunnel/)。只传送这条隧道的 JSON，账户证书 `cert.pem` 留在管理机。下例使用已核实主机密钥且可运行 `sudo -n` 的管理账号。

```sh
cloudflared tunnel login
cloudflared tunnel create orbipin-web
uuid='<上一步输出的隧道 UUID>'
ssh -T -o StrictHostKeyChecking=yes '<管理 SSH 别名>' \
  'sudo -n sh -c "cd /etc/orbipin && install -o root -g root -m 0600 /dev/null tunnel.json && cat > tunnel.json"' \
  < "$HOME/.cloudflared/$uuid.json"
```

在源站以 root 安装配置。systemd 在启动时从 `/etc/orbipin/tunnel.json` 读取凭据，交给隧道服务的临时账号。

```sh
uuid=$(python3 -c 'import json; print(json.load(open("/etc/orbipin/tunnel.json"))["TunnelID"])')
sed "s/TUNNEL_UUID/$uuid/" deploy/tunnel/config.yml > /etc/orbipin-tunnel.yml
cloudflared tunnel --config /etc/orbipin-tunnel.yml ingress validate
install -m 0644 deploy/tunnel/orbipin-tunnel.service /etc/systemd/system/orbipin-tunnel.service
systemctl daemon-reload
systemctl enable --now orbipin-tunnel
curl -fsS http://127.0.0.1:8787/readyz
curl -fsS -H 'Host: orbipin.oines.dev' -H 'X-Forwarded-Proto: https' http://127.0.0.1:18080/api/v1/health
curl -fsS --retry 10 --retry-connrefused --retry-delay 1 http://127.0.0.1:20241/ready
```

对尚无 DNS 记录的域名，在管理机执行 `cloudflared tunnel route dns orbipin-web orbipin.oines.dev`，创建指向 `<UUID>.cfargotunnel.com` 的代理 CNAME。再从外网运行 `python3 deploy/smoke.py`，确认客户端能收到 WebSocket 更新。

**已有域名迁移**时，先保留原 DNS 配置和 HTTPS 入口，单独启动回环 Caddy 站点和隧道。确认本机检查通过后，将该域名的原回源记录切换为上述代理 CNAME。等待边缘节点收敛，多次从外网验证 HTTPS 和 WebSocket 稳定后，再关闭旧入口并应用下方规则。切换期间如有异常，可恢复原 DNS 记录。

### 源站入站规则

[独立的 inet 表](tunnel/orbipin-web.nft)同时覆盖 IPv4 和 IPv6，只丢弃非回环接口上发往 Web、API 和隧道监控端口的流量，保留现有 SSH 规则。

```sh
nft -c -f deploy/tunnel/orbipin-web.nft && nft -f deploy/tunnel/orbipin-web.nft
install -D -m 0644 deploy/tunnel/orbipin-web.nft /etc/nftables.d/orbipin-web.nft
```

检查 `/etc/nftables.conf`，若已有通配规则包含此文件则无需重复添加，否则追加一行 `include "/etc/nftables.d/orbipin-web.nft"`。保留现有防火墙策略，不要覆盖主配置或清空整个规则集。确认启动配置完整后执行 `nft -c -f /etc/nftables.conf && systemctl enable nftables`，再从外网复测。

### GitHub 发布环境

在 GitHub 创建三个仅允许 `main` 的环境 `production`、`testflight`、`appstore`。仅 `appstore` 保留必选审核人。服务端变更通过检查后自动部署到 `production`。仅在 `main` 手动触发 iOS release 并选择上传目标时才使用 `testflight`。仅在 `production` 保存以下 Environment Secrets。

| 名称 | 内容 |
| --- | --- |
| `DEPLOY_HOST` | 能直连源站 SSH 的地址，不能使用被代理的 HTTP 域名 |
| `DEPLOY_KNOWN_HOSTS` | 经已有可信 SSH 连接核实的主机名与主机公钥行 |
| `DEPLOY_SSH_KEY` | 仅限受限发布账号的私钥 |

## 配置 Apple 服务

原生登录校验使用 Apple 的公开签名密钥和允许的 App ID。使用 Apple 登录前，在开发者后台启用相应权益。登录密钥用于删除账号时向 Apple 撤销授权，APNs 密钥用于推送。两者用途不同，均不写入 Git 或 App 包。

在主机的 `/etc/orbipin/keys/` 中分别放入 `signin.p8` 和 `push.p8`，目录权限 0700，密钥权限 0600，归 root 所有。systemd 会把文件映射为服务专用凭据。将已经配置的项目写入 `/etc/orbipin/production.env`，把示例中的占位文本替换为实际标识。尚未配置的项目请整组省略。

```dotenv
ORBIPIN_APPLE_TEAM_ID=<TEAM_ID>
ORBIPIN_SIGNIN_KEY_ID=<SIGN_IN_KEY_ID>
ORBIPIN_SIGNIN_KEY_FILE=/run/credentials/orbipin.service/apple_signin.p8
ORBIPIN_APNS_KEY_ID=<PUSH_KEY_ID>
ORBIPIN_APNS_KEY_FILE=/run/credentials/orbipin.service/apple_push.p8
ORBIPIN_APNS_ENV=production
```

执行 `systemctl restart orbipin` 后检查启动日志。TestFlight 使用 production 推送，开发签名使用 sandbox。未配置 APNs 时推送会被跳过。未配置登录撤销凭据时，用户删除账号后可在 Apple 账号设置中手动移除授权。

## 集成测试

使用独立的空白 PostgreSQL 17 测试库。连接角色须为数据库所有者，不能有 SUPERUSER 或 BYPASSRLS。不要让测试目录或发布脚本指向生产数据库。

```sh
export ORBIPIN_TEST_POSTGRES='postgres://orbipin@localhost/orbipin_test?sslmode=disable'
go vet ./...
go test -race -p 1 ./...
```

在 Linux 沙箱主机上可以将 `ORBIPIN_TEST_SOCKET` 指向测试沙箱 socket，再运行 `go test ./server/internal/api -run TestHostedAccounts`。测试用 Apple 身份提供器只存在于测试二进制中。真实设备的签名、推送和系统调度需要单独验收。

## 异机备份与恢复演练

[备份脚本](backup.sh)从可信 SSH 主机读取 PostgreSQL 自定义格式导出流，直接交给 [age](https://age-encryption.org/) 加密。每日一个文件，成功后才替换当天文件并清理由该脚本命名、超过七天的归档。建议使用仅允许执行数据库导出命令的独立 SSH 凭据。运行备份的机器只需要接收方公钥，恢复私钥和 `vault.key` 需分别保管。不要在公开的 GitHub Actions 上执行数据库备份。

```sh
export ORBIPIN_BACKUP_HOST=orbipin-backup
export ORBIPIN_BACKUP_RECIPIENT="$(age-keygen -y /secure/backup.agekey)"
export ORBIPIN_BACKUP_DIR="$HOME/Library/Application Support/OrbiPin/Backups"
./deploy/backup.sh
```

在隔离环境先用 `age -d -i /secure/backup.agekey backup.dump.age | pg_restore --list` 检查目录，再恢复到新的空数据库，核对表、权限和账号边界。不要覆盖运行中的数据库。脚本只备份业务库，不包含 Apple 私钥、主机配置与凭据加密密钥。

## 每日自动快照

[定时器](backup/orbipin-backup.timer)每天 UTC 01:40 在数据库主机执行 `pg_dump -Fc` 并直接使用 age 接收方公钥加密。出错保留前一次成功快照。每个归档上限 2 GiB，磁盘剩余不足 3 GiB 时任务会失败，需及时处理。成功后保留最近约三天文件。源站本地快照可用于误操作恢复，不能覆盖整机丢失。

在可信的恢复设备上安装 age，使用 `age-keygen -o backup.agekey` 生成私钥，并运行 `age-keygen -y backup.agekey > recipient` 导出接收方。仅将 `recipient` 传到服务器，确保服务器的 age 版本支持该公钥类型。在主机以 root 执行以下命令。

```sh
bash deploy/backup/install.sh /secure/recipient
systemctl list-timers orbipin-backup.timer
journalctl -u orbipin-backup.service --no-pager -n 10
```

建议定期拉取 `/var/backups/orbipin/*.dump.age` 到另一台设备，或启用下方自动异地同步，并保留凭据主密钥的离线加密副本。恢复前用 `age -d -i backup.agekey file.dump.age | pg_restore --list` 验证归档。恢复演练使用独立集群和空库。不要把已删除的用户数据直接从旧快照带回生产环境。

### 自动异地同步（S3 / Cloudflare R2，可选）

[同步脚本](backup/upload.py)由独立的无特权账号 `orbipin-backup-sync` 每天 UTC 02:10 运行，只读 `/var/backups/orbipin/` 中已用 `age` 加密的 `orbipin-YYYY-MM-DD.dump.age` 文件，并通过标准库 AWS SigV4 `PUT` 上传到对象存储。数据库备份任务仍保持无公网访问。脚本只做上传不做删除，建议为对象存储签发**仅允许写入（PutObject）**的凭据，并在存储桶侧配置 14–30 天生命周期规则。

在主机创建仅 root 可读的 `/etc/orbipin-backup-sync/`（权限 `0700`），写入下列单行文件（权限 `0600`）：

- `endpoint`：纯 HTTPS 接口地址，例如 `https://<account-id>.r2.cloudflarestorage.com`
- `bucket`：存储桶名称
- `access_key_id`、`secret_access_key`：仅限写入目标前缀的访问密钥
- `region`（可选，默认 `auto`）、`prefix`（可选，默认 `orbipin`）

在仓库根目录以 root 执行安装与首次同步验证：

```sh
bash deploy/backup/install-sync.sh
systemctl list-timers orbipin-backup-sync.timer
journalctl -u orbipin-backup-sync.service --no-pager -n 10
```
