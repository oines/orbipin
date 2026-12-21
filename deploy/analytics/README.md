# Mac 上的产品统计

在仓库根目录运行以下命令，最后一项替换成你已核对过主机密钥的 SSH 目标。已有 SSH 别名也可以直接使用。

```sh
./deploy/analytics/open root@your-origin
```

浏览器会打开 Mac 本机的 Grafana。页面显示启动时的一次快照，时间使用 UTC。需要最新数据时，在终端按 Ctrl+C 关闭，再运行一次。只关闭浏览器标签页不会停止进程。

也可以预先设置环境变量 `ORBIPIN_SSH_HOST`，之后只需执行 `./deploy/analytics/open`。请勿把主机凭据写入仓库。

## 需要什么

- Mac 上有 Homebrew、Python 3.9 或更新版本及 SSH 客户端。使用 Apple Silicon、Grafana OSS 13.4.0 验证。首次执行会通过 Homebrew 下载当前可用的 Grafana 预编译包，启动前核对 SHA-256。以实测版本为例，Homebrew 缓存约 290 MiB，每次启动另需约 850 MiB 临时空间。
- 主机已安装 [OrbiPin 统计命令和日报定时任务](../../docs/metrics.md)。SSH 使用已信任的主机密钥和非交互式认证。脚本将字段白名单和 [collect.py](collect.py) 通过标准输入交给远端 Python 运行，请仅从可信的代码版本启动。
- 默认使用现有管理员连接执行只读操作。第一项是以 `orbipin` 用户运行 `/opt/orbipin/current/orbipin-stats`（旧版本回退到 `/usr/local/bin/orbipin-stats`）。随后读取 `/var/lib/orbipin-stats/` 和可选的 `business/` 子目录中过去 30 个完整 UTC 日的日期文件。Mac 无需生产数据库、Apple 或第三方 API 凭据，不会建立数据库隧道。
- 若希望限制 SSH 权限，可在主机上单独安装经核对的 `business_fields.py` 与 `collect.py`（按顺序拼接），并为专用密钥设置只运行该文件的固定命令，禁止端口转发和交互式登录。更换统计格式后同步更新主机副本。

## 面板怎么看

页面顶部可以在六个仪表盘之间切换。默认打开「产品概览」。「增长与留存」区分主动操作和后台自动产出。「激活与使用」区分示例与 Agent，展示程序、卡片和小组件名额分布。「服务质量」显示延迟、失败和影响范围。「资源与安全」展示主机、沙箱和账号用量。「订阅与收入」用[可选日报](../../docs/analytics-imports.md)补充 Apple 统计和经营数据。

[口径说明](../../docs/metrics.md)列出了观察期、保留期、去重方法和来源。没有采集客户端浏览、通知点击或实际安装小组件事件。没有导入的订阅收入、未满周期的留存和缺失的日期留空，支持混合读取新旧版日报。

首日激活按首次登录满 24 小时的账号统计。接入进度是累计覆盖人数，私密链接被读取也算凭据已使用，不能保证用户已经完成操作。设备请求包括后台同步。活跃卡片计数无法证明用户看到了卡片。

任务结果按任务最终状态计数，推送按请求次数计数，两个成功率都排除跳过。APNs 接受请求后还可能延迟送达。各面板标明当前状态、最近完整 UTC 日、滚动 24 小时或最近导入日，下方趋势只包含昨日及更早的完整 UTC 日。百分比分母为零时显示“无样本”。有失败但没有成功时显示 0%。日报缺失时留空，不插值，也不补零。

## 隐私和运行边界

- 数据只包含时间、受限制的系统主版本分组和白名单内的数字。服务器和 Mac 两端都检查字段类型。脚本不读取个人卡片、用户标识、日志、脚本源码或令牌。
- 使用 Grafana 内置 [TestData 的数据帧模式](https://grafana.com/docs/grafana/latest/datasources/testdata/query-editor/)，明确填入现有聚合数据，不生成随机样本。Grafana 自带的 Stat、Bar gauge 和 Time series 面板在浏览器中展示这些数据。无额外数据库、插件、外部统计 SDK 或网页服务。
- [本地配置](local.ini)关闭遥测、更新检查、外部快照、插件预装和公开分享。进程只监听 `127.0.0.1` 的随机端口，使用只读 Viewer 权限。**同机其他进程在运行期间可以访问该地址**，请在可信的个人 Mac 上使用，不要转发端口。
- Ctrl+C 或正常结束会删除这次运行的配置、汇总副本、Grafana 数据库和日志，Homebrew 的软件包缓存保留。强制杀进程或断电后可能留下 `/tmp/orbipin-analytics-*` 目录，清理前确认对应进程已退出。程序不安装开机任务，不修改已有 Grafana 配置。

## 验证

```sh
# 离线测试，无需连接 SSH 或启动服务
python3 -B -m unittest discover -s deploy/analytics

# 验证线上汇总读取和本地 Grafana 的数据源、仪表盘加载，然后退出
./deploy/analytics/open root@your-origin --check

# 仅打印本地地址，手动打开浏览器
./deploy/analytics/open root@your-origin --no-open
```
