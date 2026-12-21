# 脚本沙箱

托管服务通过 Unix socket 调用独立的脚本进程。每次执行由一个新的 gVisor 实例处理，包括源码编译、模块初始化和函数调用。进程退出后才向服务端报告完成。服务端仍负责权限检查、外部请求、数据校验和事务提交。沙箱没有直接网络访问，也没有读取密钥原文的 RPC。

API 调度器和沙箱监督进程共用[固定的 4 个执行槽](../../server/internal/sandbox/slots.go)，应从同一版本构建和部署。调度器按账号轮转，同一账号的不同程序可以并行，同一程序每次只执行一个任务。账号的队列上限和任务过期规则见[运行与数据隔离](../../docs/architecture.md#运行与数据隔离)。

## 部署

在 Linux 上安装 gVisor 的 `runsc` 到 `/usr/local/bin/runsc`。需要内核允许非特权用户命名空间。以下是每个版本目录中沙箱需要的文件。目录和文件由 root 控制，服务账户只有读和执行权限。

```sh
mkdir -p "$release/rootfs"
CGO_ENABLED=0 go build -trimpath -o "$release/orbipin-sandboxd" ./server/cmd/orbipin-sandboxd
CGO_ENABLED=0 go build -trimpath -o "$release/rootfs/runner" ./server/cmd/orbipin-runner
cp deploy/sandbox/config.json "$release/config.json"
```

`rootfs/` 里只放 `runner`。服务通过 `/opt/orbipin/current` 指向当前版本。首次部署在服务器上以 root 运行 `deploy/sandbox/install.sh`。如果 [systemd 单元](orbipin-sandbox.service)有更新，也需由管理员单独安装，常规二进制发布不会更新它。API 的 systemd 单元使用 `SupplementaryGroups=orbipin-sandbox` 访问 `/run/orbipin-sandbox/runner.sock`。

手动切换版本时，执行 `systemctl restart orbipin.service orbipin-sandbox.service`。同时提交两个重启任务，systemd 才能按依赖关系先让旧 API 完成正在运行的脚本，再重启沙箱和 API。以下命令通过两个连续任务检查宿主回调，只验证基本连通和执行流程。

```sh
systemd-run --quiet --wait --collect --pipe -p User=orbipin \
  -p SupplementaryGroups=orbipin-sandbox /usr/bin/python3 "$PWD/deploy/sandbox/check.py"
```

## 执行边界

- 每个槽独立预热一个空实例，执行一次后销毁并补充。就绪探测只等待一个空闲实例应答，断开后该实例继续待命。API 的 8 秒脚本预算包含等待沙箱的时间，领取前在数据库排队的时间另计。
- 每个进程的 JS 内存上限为 32 MiB。4 个槽与监督进程共享整个 systemd 单元的内存、CPU 和任务数上限。检查主机容量时还需计入 gVisor 和预热开销，参见[资源统计](../../docs/ops-metrics.md)。
- 脚本报错且进程正常退出时，其他槽继续工作。若空闲实例意外退出、`runsc` 异常退出或预热、执行触发监督超时，监督进程停止接收任务，systemd 回收整个进程组并重启服务。此时其他正在运行的任务也可能中断。
- 单次执行最多 128 次宿主调用，其中最多 4 次网络请求、16 次日志、16 次视图写入、4 次列表读取。单条消息上限 2 MiB，双向累计 8 MiB，均按序列化后大小计算。

## 验证

本地运行 `go test -race ./server/cmd/orbipin-sandboxd ./server/internal/runtime ./server/internal/sandbox`。监督进程测试通过模拟执行器验证 4 路并行、第五个请求等待、实例替换、超时和退出。

验证真实 gVisor 时，使用专用测试单元和独立的 `RuntimeDirectory=orbipin-sandbox-test`。systemd 自动传入的 `RUNTIME_DIRECTORY` 必须是单个绝对目录。监督进程在其中创建 `runner.sock` 和 `state/`，未设置时默认使用 `/run/orbipin-sandbox`。测试单元与生产单元不能共用这个目录。以有权访问测试 socket 的账号运行以下命令。

```sh
ORBIPIN_TEST_SOCKET=/run/orbipin-sandbox-test/runner.sock \
  go test -count=1 -run '^TestIsolated' ./server/internal/runtime
```
