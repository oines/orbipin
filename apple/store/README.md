# OrbiPin 上架草稿

本目录准备 iPhone 和 iPad 首发资料。文件不会自动更新 App Store Connect，也不会触发发布。草稿对应包含四个本机示例小组件、启用 HealthKit、HomeKit 与 WeatherKit 的候选构建。提交前核对[隐私问卷草稿](privacy.md)和实际分发归档。

| 文件 | 复制到 |
| --- | --- |
| [英语（美国）](en-US/metadata.json) | English (U.S.) 对应字段 |
| [简体中文](zh-Hans/metadata.json) | 简体中文对应字段 |
| [英文审核备注](review-notes.txt) | App 审核信息 → 备注 |

元数据中的 `name` 和 `subtitle` 属于 App 信息。`promotionalText`、`description`、`keywords` 和 `supportURL` 属于版本信息。`privacyPolicyURL` 填在 App 隐私页。复制字段的实际内容，描述中的换行请保留。首个版本没有「此版本的新增内容」字段。

在仓库根目录运行以下命令，检查字节长度、语言、示例名称和关键入口。最终版仍需人工检查设备上的操作与文案是否吻合。

```sh
python3 -B -m unittest discover -s apple/store
```

## 上架前核对

- [ ] 核对首发国家和地区，使用「特定国家或地区」，暂不选择中国大陆。确保所选商店满足各自的合规要求。简体中文是产品语言选项，与销售地区分别设置。
- [ ] 核对实际发行人、版权、审核联系人、价格和类别。类别建议首选「效率」，备选「工具」。按正式构建如实完成年龄、内容版权、加密与隐私问卷。
- [ ] 确认 [支持页面](https://orbipin.oines.dev/support) 和 [隐私政策](https://orbipin.oines.dev/privacy) 在两个语言环境中都能打开。确认支持与隐私邮箱 `lky02@icloud.com` 可收信，并在页面中公开显示。审核联系方式另在 App Store Connect 核对。
- [ ] 根据[发布步骤](../README.md)上传具备 App Store 分发资格的新构建，核对 App 与小组件版本、构建号一致。使用 TestFlight Internal Only 上传的版本无法提交正式审核。
- [ ] 审核需要联网登录才能完整测试。先核实 Apple 对本次单点登录应用的访问要求并提供合适的审核访问方式。备注解释「通过 Apple 登录」的操作。不要填写虚构账号、开发者自己的 Apple 密码或私有 Agent 链接。如因法律或安全义务无法提供演示账号，拟用完整演示模式替代时，按指南 2.1(a) 先取得 Apple 批准。
- [ ] 逐项复走 [审核备注](review-notes.txt)。退出登录后离线打开「体验示例」，在「今日单词」查看释义和换词，在「计数器」加减和重置，在「出门清单」勾选和取消，在「专注计时」开始 25 分钟倒计时，再暂停、继续和重置。关闭试用后进度不带入安装的小组件。
- [ ] 联网登录，在首页点「＋ → 示例小组件」，逐一添加四个示例，确认拒绝通知授权不影响添加。核实新账号的「自动化」列表仍为空，旧账号原有的自动化、小组件及数据未被覆盖。断网后在主屏幕和 App 中交替操作，确认同一设备共用进度，不同设备的进度各自独立。
- [ ] 「专注计时」只在小组件中显示倒计时，不响铃、不启动实时活动。在支持的 iPhone 上另用已配置实时活动的自动化核实锁屏、灵动岛和按钮交互。受系统调度影响，避免承诺即时或精确到点送达。
- [ ] 在首页核对「＋ → 让 Agent 创建 → 复制指令」和「＋ → 接入 Agent」。查看授权说明，点「允许并生成指令」。若验收时创建了临时授权，完成后在「设置 → Agent」吊销。在「自动化」中打开一项核对启停、运行条件、下次运行时间或 Webhook 地址（仅适用时显示）、凭据授权和运行记录。在专用测试账号核对「设置 → 删除账号」和再次验证。
- [ ] 从「设置 → 权限」检查实际可用的授权项。测试远程请求的拒绝与批准、本机小组件声明和系统授权的差异、前台限制及撤权后的处理。核对签名、限网范围与 Apple Weather 署名，记录 HealthKit 和 HomeKit 真机测试结果。参考[本机系统操作](../../docs/system-apis.md)。
- [ ] 核对每种语言的真实截图。现有构建支持 iPhone 和 iPad，两者均需展示实际 App。若素材或审核步骤有变，同步更新本目录。

## 截图建议

每种语言优先准备一套带灵动岛的中等显示屏 iPhone 竖屏截图（1179 × 2556 或 1206 × 2622），以及一套 13 英寸 iPad 竖屏截图（2048 × 2732 或 2064 × 2752）。每种尺寸 1 到 10 张，使用 PNG 或 JPEG，提交前按实际 SDK 和 Apple 当前规范复核。

1. OrbiPin 首页。展示已添加的小组件和自动化入口。
2. 小组件详情页。展示「今日单词」翻面的效果和词表，或「出门清单」的操作。
3. 示例小组件或样式预览。展示如何添加小组件或切换预览尺寸。预览要保留预览身份，真实系统小组件和实时活动画面仅使用支持该功能的设备截图。

截图不使用真实个人资料、测试员身份、密钥、私密指令、设备名称或凭据。不要把生成的通知样稿、离线检查器出图、外部 Agent 对话或其他平台 UI 作为真实 App 截图。

## Apple 官方资料

[App 信息](https://developer.apple.com/help/app-store-connect/reference/app-information/app-and-compliance-information/) · [版本字段和审核备注](https://developer.apple.com/help/app-store-connect/reference/app-information/platform-version-information/) · [截图尺寸](https://developer.apple.com/help/app-store-connect/reference/app-information/screenshot-specifications/) · [审核指南](https://developer.apple.com/app-store/review/guidelines/)
