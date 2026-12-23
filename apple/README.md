# OrbiPin Apple 客户端

iPhone 和 iPad 共享一套程序、卡片和 Agent 授权。Apple 芯片 Mac 直接运行同一款 iOS/iPadOS App。工程只发布 iOS 主 App 和小组件扩展，Mac 没有单独的菜单栏入口。所有布局使用 View v2，云端自动化和本机交互分别执行。

## 登录和退出

首次打开时点“通过 Apple 登录”。同一 Apple 账号可在 iPhone、iPad 和 Apple 芯片 Mac 访问同一个工作区，无需配对或指定服务端。默认服务地址为 `https://orbipin.oines.dev`。旧版自托管凭据不会发送给托管服务，也不会迁移旧工作区的数据。

- 添加设备只需在新设备登录。通过“设置 → 设备”给设备改名或移除其他设备。
- 在“设置”退出登录，当前设备和小组件会清除本机登录信息及卡片缓存，其他设备不变。离线时可只清除本机数据，之后需要在设备列表中移除旧记录。
- “设置 → 删除账号”要求再次通过 Apple 验证。服务端确认删除后，所有设备和 Agent 的访问权限都将失效。需要手动撤销 Apple 授权时，前往 Apple 账号的“通过 Apple 登录”选择 OrbiPin。

## 首页

登录前点「先试玩示例」，无需网络即可试用四个小组件。登录后从「＋」接入 Agent、复制创建指令或添加示例。在「我的小组件」直接使用按钮和开关，点标题进入小组件页。顶部可切换尺寸和明暗外观。桌面小组件的控件会执行实际操作，锁屏和实时活动样式仅供预览。往下可查看添加步骤、修改展示位置、进入来源自动化、复制给 Agent 的修改指令或删除。也可以长按首页卡片删除。

自动化按运行条件分组说明，每项都有自己的记录、权限与凭据。系统日历、提醒事项、位置与 AlarmKit 通过主 App 的[设备请求](../docs/requests.md)处理。Mac 上可管理卡片和自动化，设备请求由符合条件的 iPhone 或 iPad 领取。

## 哪些操作会影响其他设备

| 操作 | 影响 |
| --- | --- |
| 停用程序 | 暂停运行和展示，保留程序和卡片 |
| 删除程序 | 永久删除程序和直接发布的内容，停止通知。独立小组件保持不变 |
| 删除独立卡片 | 从所有设备删除这张卡片 |
| 更改展示位置 | 所有设备同步。全部关闭后只在 App 内查看 |
| 调整首页顺序 | 只改变当前设备的排序 |
| 添加系统小组件 | 在 iPhone 或 iPad 的主屏幕手动添加 OrbiPin，再编辑小组件选择卡片 |

「设置」提供 Agent、设备和凭据的管理入口。运行记录在各自的自动化详情里。吊销 Agent 后，已创建的程序仍可运行。凭据值保存后无法回读。修改脚本或权限后，需要重新授权程序使用凭据。

## 开发与验证

App 最低支持 iOS 17 和 iPadOS 17。macOS 上的[离线预览工具](OrbiPinRender/README.md)单独通过 Swift Package Manager 构建。在仓库的 `apple/` 目录执行以下命令。工程定义在 `project.yml`，变更目标、源文件或资源后用 XcodeGen 重新生成工程。

```sh
xcodegen generate
xcodebuild -project OrbiPin.xcodeproj -scheme OrbiPin \
  -destination 'generic/platform=iOS Simulator' build CODE_SIGN_IDENTITY=-
```

iOS 测试使用 `OrbiPin` scheme 和本机已安装的模拟器。共享测试覆盖登录与账号删除协议、钥匙串故障、私有凭据隔离、并发同步、布局降级和动作构造。Apple 账号登录、APNs 送达、系统小组件和灵动岛交互还需要在支持的设备上验证。

真机签名需为 `OrbiPinApp` 和 `OrbiPinWidgets` 选择开发团队，并配置相应 Bundle ID 和共享 App Group `group.com.orbipin.app`。iOS 推送通过 `APS_ENVIRONMENT` 区分 Debug 的 `development` 与 Release 的 `production`。

### 代码分工

| 路径 | 职责 |
| --- | --- |
| `OrbiPinCore/Sources` | 协议模型、登录与管理客户端、Keychain、设备会话、快照合并、卡片分组、布局选择 |
| `OrbiPinShared` | 首页、小组件页、设置、程序管理与中英文资源 |
| `OrbiPinUI/Sources` | 原生节点渲染、色彩和排版、SF Symbol 回退、交互控件与紧凑布局 |
| `OrbiPinApp/Sources` | 实时活动、推送和经过审批的设备请求 |
| `WidgetEngine`、`OrbiPinCore/Sources/WidgetRuntime.swift` | 本机脚本执行、View v2 校验和跨进程缓存 |
| `OrbiPinWidgets`、`OrbiPinIntents` | 小组件时间线、Live Activity、按钮和开关对应的 App Intent |
| `OrbiPinCore/Tests` | 协议、运行时和设备请求测试 |

### 凭据、同步与展示

登录和删除账号时，客户端从服务端请求一次性 nonce，传给 AuthenticationServices，提交 Apple 身份令牌及授权码。登录不请求姓名或邮箱。只向固定 HTTPS 地址发起请求，拒绝凭证重定向。客户端在前台及收到 Apple 授权变更通知时检查授权状态。

设备令牌存放在 App Group 钥匙串中，供本机小组件和 App Intent 访问。主 App 的管理凭据单独存放在私有钥匙串，两个令牌均不进入共享偏好。任一保存失败都会回滚登录。重启后以服务端的设备状态确认管理权限，退出或撤销设备会清理本机凭据和卡片快照。

WebSocket 推送更新，重连或收到 `cards.changed` 后用 `GET /api/v1/device/state` 重新同步。`SurfaceState` 按 ID 和版本合并快照与增量，防止旧响应覆盖新内容。小组件优先按 `cardId` 选择，兼容旧 `surfaceId`。暂停或移除后，已选小组件不会自动改为另一张卡片。

系统展示优先使用专用变体。缺少布局或空间不足时，`CompactLayout` 与 `OrbiPinFittingView` 选择图标、计时器或短摘要。iOS 26 起可通过 `WidgetPushHandler` 登记小组件推送。实时活动只携带必要的视图子集，保留原始绑定以控制载荷大小。详见 [Apple 展示能力](../docs/apple-capabilities.md)。

中号 v2 小组件先尝试原布局，空间不足时优先减少留白，再考虑摘要。辅助功能大字号保留原有降级策略。Go 预览仅用于估算，不能据此判断 WidgetKit 最终会选中哪一档布局。

### 小组件按钮与本机进度

带有 `script` 的独立小组件，其动作全部交给本机处理。桌面与锁屏小组件通过扩展内的 `WidgetExtensionActionIntent` 执行，App 内按钮调用同一套运行时。每次点击在新建的 QuickJS 实例中先调用同步的 `onAction(ctx)`，再调用一次 `render(ctx)` 得到完整的 View v2。渲染失败会保留上次提交的进度和视图。脚本无法调用系统操作、发起网络请求或使用远程图片。用户主动点开的 URL 另由系统处理。

缓存按设备和展示面分开存放，状态和所有尺寸的视图一起原子写入 App Group。同设备上的 App 和扩展共用一份进度。首次安装、脚本或输入更新、缺失缓存或倒计时到期时才需要重建，切换尺寸和外观可直接读取。点击提交后 10 秒内的时间线请求优先用本机结果。WidgetKit 不提供刷新原因，期间合并送达的云端更新可能延后到下一轮同步。常规时间线和编辑小组件时仍会联网同步定义。

不带脚本的卡片由原始 `surfaceId` 和 `actionId` 定位云端动作。HTTP 202 表示已接收，`triggered` 表示是否已排队。实时活动使用单独的 `LiveActivityIntent`，在 App 进程中提交动作。实时活动不能携带本地脚本。详见[视图与动作协议](../protocol/README.md)。

## 准备 Apple Developer 账号

1. 在 Identifiers 为 `com.orbipin.app` 启用 Sign in with Apple、App Groups 和 Push Notifications。为 `com.orbipin.app.widgets` 启用 App Groups 和 Push Notifications，两个目标都关联 `group.com.orbipin.app`。
2. 在 Apple 芯片 Mac 上验收时，使用 iOS/iPadOS 构建，检查登录、卡片同步与离线交互。
3. 在 App Store Connect 创建与主 App 匹配的应用记录。配置服务端允许的 Apple 客户端 ID、Sign in with Apple 撤销凭据与 APNs 生产凭据。TestFlight 走生产推送。登录授权密钥和推送密钥均留在服务端。
4. 本机发布时，在 Xcode → Settings → Accounts 登录有分发权限的团队账号。GitHub Actions 使用下文的手动签名流程。
5. 在真机验证首次登录、另一台设备登录、移除设备、注销、重新登录、删除账号，并在实际锁屏与桌面检查活动和推送。模拟器构建和单元测试无法替代这些验证。

## 发布到 TestFlight

所有上传都必须保留外测资格（`APP_STORE_ELIGIBLE`），包括只发内测的版本。先分发给 `OrbiPin Internal`，需要外测时再将同一构建加入外部组。请先在 App Store Connect 核对最新构建号，上传时使用新号码。

第一次上传使用 iOS 26.2 SDK，Apple 已给出升级提醒。按 [Apple 提交要求](https://developer.apple.com/app-store/submitting/)，2027 年 4 月起上传的 iOS 构建需要 iOS 27 或更新的 SDK。请在此之前升级本机和 CI 使用的 Xcode，用 `xcrun --sdk iphoneos --show-sdk-version` 核对。最低支持系统仍为 iOS 17。

### 本机自动签名

在仓库根目录运行[本机发布脚本](scripts/local_release.py)。脚本使用已登录的 Xcode 账号，团队 ID 也可通过 `--team-id` 指定。

```sh
export ORBIPIN_APPLE_TEAM_ID='<你的开发团队 ID>'
python3 -B apple/scripts/local_release.py 1.0 2 --upload
```

`--upload` 会在归档后上传可转外测的标准 TestFlight 构建及调试符号，不会自动邀请外部用户或提交审核。省略 `--upload` 只生成本机归档。前两个参数分别是版本号和构建号。脚本不会自动改号，并校验主 App、小组件的标识、版本和 dSYM。归档与调试符号留在 `~/Library/Developer/Xcode/Archives/日期/`，可通过 Xcode → Window → Organizer 找到。

脚本拒绝覆盖已有归档，并检查本机其他日期的同版本、同构建号记录。其他机器和 CI 上的上传记录仍以 App Store Connect 为准。若已经归档或上传中断，先查 Apple 的处理状态。确认未收到时，可从 Organizer 选择对应归档，用 App Store Connect 分发方式重试，切勿选择 [TestFlight Internal Only](https://developer.apple.com/help/app-store-connect/test-a-beta-version/add-internal-testers/)。

### GitHub Actions 自动测试与手动发布

[CI](../.github/workflows/ci.yml) 和 [预览工具检查](../.github/workflows/preview.yml) 在创建或更新 PR 以及推送到 `main` 时按变更路径运行。开发分支可以先开草稿 PR 获取检查结果。只更新服务端时，主仓 `main` 在服务端测试和密钥扫描通过后自动部署 API，无需编译或上传客户端。修改 Apple 客户端代码后，PR 和手动上传都必须通过 iOS 和离线渲染器测试。合入主干后，[Apple 检查](../.github/workflows/apple-checks.yml) 独立运行，不占用服务端部署队列。发布脚本和商店资料的离线检查在 Linux 上运行。即使同一提交同时修改了服务端和客户端，推送也不会发包。

只有在 `oines/orbipin` 的 `main` 手动运行 [iOS release](../.github/workflows/apple-release.yml) 才能通过 GitHub Actions 上传或晋升构建。

- 手动上传会执行密钥扫描和发布工具检查。同一提交在 `main` 上通过了 Apple 测试时，直接复用该结果。没有通过记录或查询失败时，上传前会运行 Apple 测试。无需等待服务端构建或部署。版本号留空时读取 `project.yml` 的 `MARKETING_VERSION`。构建号需显式填写，并先在 App Store Connect 核实该号尚未使用。
- 上传后会校验构建具备外测资格（`APP_STORE_ELIGIBLE`）且已分发给 `OrbiPin Internal` 内部组。该组须在 App Store Connect 中启用自动分发。真机验证通过后，可手动将同一构建晋升到公测组或正式提审，无需重打包。
- 工作流在打包前校验证书与描述文件的有效期。已过期时立即停止，剩余不足 30 天时在 GitHub Actions 发出警告。归档上传在 Apple Silicon macOS 上完成，随后的 Apple 处理与内部组分配轮询移交 Linux Runner 执行。
- Apple 处理超过 30 分钟时，先看 App Store Connect 的上传状态。已出现在构建列表的同号构建可以在原 iOS release 运行中选择 **Re-run failed jobs**，仅重跑 Linux 轮询检查，不会重新占用 macOS 打包或再次上传。被 Apple 判为无效的包需要修复后重新构建。
- `testflight` 环境只接受 `main` 分支，无需人工批准。`appstore` 单独保留必选审核人，外测晋升（`beta`）与正式提审（`appstore`）均走 `appstore` 环境。合入前请检查工作流、Xcode 工程与构建脚本的改动。

### 签名凭据与手动发布

用同一张 Apple Distribution 证书为 iOS 主 App 和小组件分别创建 App Store Connect 分发描述文件。到期前轮换签名证书和两份描述文件，权限变更后也需重新生成相应文件。私钥和描述文件仅在 GitHub 的发布环境中保存。若没有本机备份，轮换时须重新签发，不能从 GitHub 下载旧密钥。

以下均为 **Environment secrets**。两个环境分别使用独立的 App Store Connect [团队 API 密钥](https://developer.apple.com/help/app-store-connect/get-started/app-store-connect-api/)，上传使用 Developer 权限，正式提审使用 App Manager。团队密钥在对应角色下可访问团队其他 App。限制可审批人员，发现泄露立即吊销。

| 名称 | 环境 | 内容 |
| --- | --- | --- |
| `ASC_KEY_ID` | 两者 | 对应环境的 Key ID |
| `ASC_ISSUER_ID` | 两者 | 团队的 Issuer ID |
| `ASC_KEY_P8_BASE64` | 两者 | 对应私钥 `.p8` 文件的 Base64 |
| `IOS_DISTRIBUTION_P12_BASE64` | testflight | Apple Distribution `.p12` 的 Base64 |
| `IOS_DISTRIBUTION_PASSWORD` | testflight | `.p12` 的导出密码 |
| `IOS_APP_PROFILE_BASE64` | testflight | iOS 主 App 的 `.mobileprovision` 的 Base64 |
| `IOS_WIDGETS_PROFILE_BASE64` | testflight | iOS 小组件的 `.mobileprovision` 的 Base64 |

在本机用 `base64 < "$FILE" | gh secret set ASC_KEY_P8_BASE64 --env testflight` 可直接从文件写入对应环境。替换文件、名称和环境即可录入其他 Base64 凭据。不要把私钥、证书、令牌、签名包放进仓库、工作流输入或公开制品。

在 Actions → iOS release → Run workflow 选择 `main`，输入版本号、构建号，并选择发布目标。

| 目标 | 环境 | 操作 |
| --- | --- | --- |
| `testflight`（默认） | `testflight` | 上传可供内测、外测或后续提审的常规构建，并验证进入 `OrbiPin Internal`。版本号留空时默认读取 `project.yml`。不自动邀请外部用户或提审 |
| `beta` | `appstore` | 选择已验证通过的同一构建，更新中英文测试说明（可选），加入外部测试组（默认 `Public Beta`）并按需提交 Beta App Review，不重打包 |
| `appstore` | `appstore` | 选择已上传、可提审且完成测试的同一构建，提交 App Review，不重打包 |

`testflight` 在一次性 macOS Runner 的临时钥匙串中导入签名身份，校验证书与描述文件有效期后归档主 App 和小组件，直接[上传 App Store Connect](https://developer.apple.com/help/app-store-connect/manage-builds/upload-builds/) 并轮询校验处理结果。签名包不发布为 GitHub 制品。首次外测前，请先在 App Store Connect 填写 TestFlight 测试信息、审核联系人并创建外部测试组（公开链接在首次 Beta App 审核通过后开启）。

### 正式提审

在 App Store Connect 准备对应版本的页面、截图、[隐私政策](https://orbipin.oines.dev/privacy)、[支持页面](https://orbipin.oines.dev/support)和审核信息，将发布方式设为手动。选择 `appstore` 后，审批通过才会按 Bundle ID、iOS 平台、版本号和构建号查找有效、未过期且[可正式送审的构建](https://developer.apple.com/documentation/appstoreconnectapi/buildaudiencetype)。脚本只将目标版本加入新建的[审核提交](https://developer.apple.com/documentation/appstoreconnectapi/review-submissions)，不会重打包或替换已选的其他构建。若提交中断，先检查审核草稿。通过审核后手动发布。

### 隐私与加密

[隐私清单](OrbiPinShared/PrivacyInfo.xcprivacy)声明使用 UserDefaults 的原因，并列出与账号关联的数据。用户 ID 和产品交互用于 App 功能与分析。设备 ID、其他用户内容、姓名、精准位置和其他诊断数据用于 App 功能。日程中可选的组织者和受邀人字段可能含姓名。当前未声明跨应用跟踪。发布前对照[申报草稿](store/privacy.md)和归档隐私报告核对 [App Store Connect 申报](https://developer.apple.com/app-store/app-privacy-details/)。

iPhone 在预览时按需申请日历、提醒事项、闹钟和计时器或使用期间的精准定位权限。每个请求仍要用户确认才会修改本机数据或将结果经托管服务交给指定 Agent 或程序。定位请求只分享一次。设备在受文件保护、排除备份的目录暂存执行记录与待补交结果。回执确认后删除对应记录，过期记录在下次检查时清理。闹钟标题另存于本机，用于显示当前由 OrbiPin 安排的项目。

服务端对请求输入和结果加密存储，通常从创建起约 24 小时后清理。程序写入卡片、状态或发给外部服务的数据有独立的可见范围和保留期限。详见[请求流程和访问范围](../docs/architecture.md#iphone-请求)。

iOS App 仅使用系统提供的加密功能，`ITSAppUsesNonExemptEncryption` 设为 `false`。引入其他加密实现前请重新核对 [Apple 加密文档要求](https://developer.apple.com/help/app-store-connect/reference/app-information/export-compliance-documentation-for-encryption/)。

发布工具的离线测试可在仓库根目录执行 `python3 -B -m unittest discover -s apple/scripts`，无需 Apple 凭据。

## 本地上传后的内测核对

本机已通过 Xcode 账号上传时，运行 iOS release，选 `destination=testflight`、`verify_only=true` 并填写对应版本和构建号。该路径只查询 Apple 处理状态、外测资格和 OrbiPin Internal 组分配，不重复签名、上传或外发。Xcode 自动管理的分发描述文件不能用于手动签名。
